package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/samber/hot"
	"golang.org/x/sync/singleflight"
)

const (
	defaultKetoTimeout       = 2 * time.Second
	defaultKetoCacheTTL      = 10 * time.Second
	defaultKetoCacheCapacity = 10_000

	ketoNamespaceStudy       = "Study"
	ketoNamespaceSite        = "Site"
	ketoNamespaceParticipant = "Participant"

	ketoRelationView               = "view"
	ketoRelationSwitchParticipants = "switch_participants"
)

// KetoConfig configures the Ory Keto Read API ReBAC Authorizer.
type KetoConfig struct {
	ReadURL       string
	Timeout       time.Duration
	CacheTTL      time.Duration
	CacheCapacity int
	DisableCache  bool
	HTTPClient    *http.Client
}

// KetoAuthorizer evaluates Study, Site, Participant, and UI capability permissions against
// Ory Keto's internal Read API (fail-closed on any missing input, HTTP error, or timeout).
type KetoAuthorizer struct {
	checkURL string
	client   *http.Client
	cache    *hot.HotCache[string, bool]
	sf       singleflight.Group
	logger   *slog.Logger
}

// Compile-time checks that *KetoAuthorizer implements Authorizer and CapabilityChecker.
var (
	_ Authorizer        = (*KetoAuthorizer)(nil)
	_ CapabilityChecker = (*KetoAuthorizer)(nil)
)

// NewKetoAuthorizer builds a fail-closed Ory Keto Authorizer.
func NewKetoAuthorizer(conf KetoConfig, logger *slog.Logger) (*KetoAuthorizer, error) {
	base := strings.TrimRight(strings.TrimSpace(conf.ReadURL), "/")
	if base == "" {
		return nil, errors.New("keto read URL is required")
	}
	timeout := conf.Timeout
	if timeout <= 0 {
		timeout = defaultKetoTimeout
	}
	client := conf.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 100,
				IdleConnTimeout:     90 * time.Second,
			},
		}
	}
	if logger == nil {
		logger = slog.Default()
	}

	var decisionCache *hot.HotCache[string, bool]
	if !conf.DisableCache {
		ttl := conf.CacheTTL
		if ttl <= 0 {
			ttl = defaultKetoCacheTTL
		}
		capSize := conf.CacheCapacity
		if capSize <= 0 {
			capSize = defaultKetoCacheCapacity
		}
		decisionCache = hot.NewHotCache[string, bool](hot.WTinyLFU, capSize).
			WithTTL(ttl).
			WithJanitor().
			Build()
	}

	return &KetoAuthorizer{
		checkURL: base + "/relation-tuples/check",
		client:   client,
		cache:    decisionCache,
		logger:   logger,
	}, nil
}

// Shutdown stops the decision cache janitor.
func (k *KetoAuthorizer) Shutdown() error {
	if k != nil && k.cache != nil {
		k.cache.StopJanitor()
	}
	return nil
}

// CanViewStudy checks Study:<studyID>#view for the caller.
func (k *KetoAuthorizer) CanViewStudy(ctx context.Context, p Principal, studyID string) bool {
	if p.Subject == "" || studyID == "" {
		return false
	}
	allowed, _ := k.check(ctx, ketoNamespaceStudy, studyID, ketoRelationView, p.Subject)
	return allowed
}

// CanSwitchParticipants evaluates Study:<studyID>#switch_participants directly from Keto OPL.
func (k *KetoAuthorizer) CanSwitchParticipants(ctx context.Context, p Principal, studyID string) bool {
	if p.Subject == "" || studyID == "" {
		return false
	}
	allowed, _ := k.check(ctx, ketoNamespaceStudy, studyID, ketoRelationSwitchParticipants, p.Subject)
	return allowed
}

// CanViewParticipant checks Site:<studyID>/<site-slug>#view first (admins/coordinators/monitors),
// falling back to Participant:<studyID>/<participantID>#view (participant self-access).
func (k *KetoAuthorizer) CanViewParticipant(ctx context.Context, p Principal, res ParticipantResource) bool {
	if p.Subject == "" || res.StudyID == "" {
		return false
	}
	if res.Site != "" {
		siteObj := formatKetoSiteObject(res.StudyID, res.Site)
		allowed, err := k.check(ctx, ketoNamespaceSite, siteObj, ketoRelationView, p.Subject)
		if allowed {
			return true
		}
		if err != nil {
			return false
		}
	}
	if res.ParticipantID != "" {
		partObj := res.StudyID + "/" + strings.TrimSpace(res.ParticipantID)
		allowed, _ := k.check(ctx, ketoNamespaceParticipant, partObj, ketoRelationView, p.Subject)
		return allowed
	}
	return false
}

func formatKetoSiteObject(studyID, site string) string {
	slug := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(site))), "-")
	return studyID + "/" + slug
}

func (k *KetoAuthorizer) check(ctx context.Context, namespace, object, relation, subjectID string) (bool, error) {
	cacheKey := namespace + "|" + object + "|" + relation + "|" + subjectID
	if k.cache != nil {
		if allowed, found, err := k.cache.Get(cacheKey); err == nil && found {
			return allowed, nil
		}
	}

	val, err, _ := k.sf.Do(cacheKey, func() (any, error) {
		if k.cache != nil {
			if allowed, found, err := k.cache.Get(cacheKey); err == nil && found {
				return allowed, nil
			}
		}
		allowed, rpcErr := k.checkHTTP(ctx, namespace, object, relation, subjectID)
		if rpcErr != nil {
			return false, rpcErr
		}
		if k.cache != nil {
			k.cache.Set(cacheKey, allowed)
		}
		return allowed, nil
	})
	if err != nil {
		k.logger.WarnContext(ctx, "keto check failed (fail-closed)",
			slog.String("namespace", namespace),
			slog.String("object", object),
			slog.String("relation", relation),
			slog.String("subject", subjectID),
			slog.String("error", err.Error()),
		)
		return false, err
	}
	allowed, ok := val.(bool)
	return ok && allowed, nil
}

func (k *KetoAuthorizer) checkHTTP(ctx context.Context, namespace, object, relation, subjectID string) (bool, error) {
	body, err := json.Marshal(map[string]string{
		"namespace":  namespace,
		"object":     object,
		"relation":   relation,
		"subject_id": subjectID,
	})
	if err != nil {
		return false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.checkURL, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := k.client.Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()

	// Keto returns 200 {"allowed":true} or 403 {"allowed":false}. Any other status is an error.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusForbidden {
		return false, fmt.Errorf("keto check returned status %d", resp.StatusCode)
	}

	var out struct {
		Allowed bool `json:"allowed"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return false, err
	}
	return out.Allowed, nil
}
