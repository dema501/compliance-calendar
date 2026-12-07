package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	rts "github.com/ory/keto/proto/ory/keto/relation_tuples/v1alpha2"
	"github.com/samber/hot"
	"golang.org/x/sync/singleflight"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	defaultKetoRPCTimeout    = 2 * time.Second
	defaultKetoCacheTTL      = 10 * time.Second
	defaultKetoCacheCapacity = 10_000

	ketoNamespaceStudy       = "Study"
	ketoNamespaceSite        = "Site"
	ketoNamespaceParticipant = "Participant"

	ketoRelationView               = "view"
	ketoRelationSwitchParticipants = "switch_participants"
)

// KetoConfig configures the Ory Keto gRPC Read API ReBAC Authorizer.
type KetoConfig struct {
	GRPCAddr      string
	RPCTimeout    time.Duration
	CacheTTL      time.Duration
	CacheCapacity int
	DisableCache  bool
}

// KetoAuthorizer evaluates Study, Site, Participant, and UI capability permissions against
// Ory Keto over native gRPC (fail-closed on any missing input, gRPC error, or timeout).
type KetoAuthorizer struct {
	client     rts.CheckServiceClient
	conn       *grpc.ClientConn
	rpcTimeout time.Duration
	cache      *hot.HotCache[string, bool]
	sf         singleflight.Group
	logger     *slog.Logger
}

// Compile-time checks that *KetoAuthorizer implements Authorizer and CapabilityChecker.
var (
	_ Authorizer        = (*KetoAuthorizer)(nil)
	_ CapabilityChecker = (*KetoAuthorizer)(nil)
)

// NewKetoAuthorizer dials the Ory Keto gRPC Read server (e.g. keto:4466) and builds a fail-closed Authorizer.
func NewKetoAuthorizer(conf KetoConfig, logger *slog.Logger) (*KetoAuthorizer, error) {
	addr := strings.TrimSpace(conf.GRPCAddr)
	addr = strings.TrimPrefix(addr, "http://")
	addr = strings.TrimPrefix(addr, "https://")
	if addr == "" {
		return nil, errors.New("keto gRPC address is required")
	}

	conn, err := grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("create keto gRPC client for %q: %w", addr, err)
	}

	authz := NewKetoAuthorizerWithClient(rts.NewCheckServiceClient(conn), conf, logger)
	authz.conn = conn
	return authz, nil
}

// NewKetoAuthorizerWithClient builds a KetoAuthorizer around an existing gRPC CheckServiceClient
// (ideal for bufconn-backed in-process tests).
func NewKetoAuthorizerWithClient(client rts.CheckServiceClient, conf KetoConfig, logger *slog.Logger) *KetoAuthorizer {
	timeout := conf.RPCTimeout
	if timeout <= 0 {
		timeout = defaultKetoRPCTimeout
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
		client:     client,
		rpcTimeout: timeout,
		cache:      decisionCache,
		logger:     logger,
	}
}

// Shutdown stops the decision cache janitor and closes the gRPC connection.
func (k *KetoAuthorizer) Shutdown() error {
	if k == nil {
		return nil
	}
	if k.cache != nil {
		k.cache.StopJanitor()
	}
	if k.conn != nil {
		return k.conn.Close()
	}
	return nil
}

// CanViewStudy checks Study:<studyID>#view for the caller over gRPC.
func (k *KetoAuthorizer) CanViewStudy(ctx context.Context, p Principal, studyID string) bool {
	if p.Subject == "" || studyID == "" {
		return false
	}
	allowed, _ := k.check(ctx, ketoNamespaceStudy, studyID, ketoRelationView, p.Subject)
	return allowed
}

// CanSwitchParticipants evaluates Study:<studyID>#switch_participants directly from Keto OPL over gRPC.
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
		allowed, rpcErr := k.checkRPC(ctx, namespace, object, relation, subjectID)
		if rpcErr != nil {
			return false, rpcErr
		}
		if k.cache != nil {
			k.cache.Set(cacheKey, allowed)
		}
		return allowed, nil
	})
	if err != nil {
		k.logger.WarnContext(ctx, "keto gRPC check failed (fail-closed)",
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

func (k *KetoAuthorizer) checkRPC(ctx context.Context, namespace, object, relation, subjectID string) (bool, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, k.rpcTimeout)
	defer cancel()

	resp, err := k.client.Check(rpcCtx, &rts.CheckRequest{
		Tuple: &rts.RelationTuple{
			Namespace: namespace,
			Object:    object,
			Relation:  relation,
			Subject:   rts.NewSubjectID(subjectID),
		},
	})
	if err != nil {
		return false, err
	}
	return resp.GetAllowed(), nil
}
