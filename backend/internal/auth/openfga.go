package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/samber/hot"
	"golang.org/x/sync/singleflight"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	defaultOpenFGARPCTimeout    = 2 * time.Second
	defaultOpenFGACacheTTL      = 10 * time.Second
	defaultOpenFGACacheCapacity = 10_000

	relationView = "view"
)

// OpenFGAConfig configures the gRPC OpenFGA ReBAC + ABAC Authorizer.
type OpenFGAConfig struct {
	GRPCAddr      string
	StoreID       string
	ModelID       string
	APIToken      string
	RPCTimeout    time.Duration
	CacheTTL      time.Duration
	CacheCapacity int
	// DisableCache turns off the in-memory decision cache when true (useful for strict 0s revocation tests).
	DisableCache bool
	// Now provides the current time for ABAC CEL condition context (defaults to time.Now).
	Now func() time.Time
}

// OpenFGAAuthorizer evaluates study and site permissions against OpenFGA over gRPC.
// Decisions are fail-closed: any missing input, gRPC error, or timeout returns false.
type OpenFGAAuthorizer struct {
	client     openfgav1.OpenFGAServiceClient
	conn       *grpc.ClientConn
	storeID    string
	modelID    string
	apiToken   string
	rpcTimeout time.Duration
	cache      *hot.HotCache[string, bool]
	sf         singleflight.Group
	now        func() time.Time
	logger     *slog.Logger
}

// Compile-time check that *OpenFGAAuthorizer implements Authorizer.
var _ Authorizer = (*OpenFGAAuthorizer)(nil)

// NewOpenFGAAuthorizer dials the OpenFGA gRPC server and builds a fail-closed Authorizer.
// Call Shutdown() on application exit to stop the cache janitor and close the gRPC connection.
func NewOpenFGAAuthorizer(conf OpenFGAConfig, logger *slog.Logger) (*OpenFGAAuthorizer, error) {
	if strings.TrimSpace(conf.GRPCAddr) == "" {
		return nil, errors.New("openfga gRPC address is required")
	}
	if strings.TrimSpace(conf.StoreID) == "" {
		return nil, errors.New("openfga store ID is required")
	}

	conn, err := grpc.NewClient(
		conf.GRPCAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("create openfga gRPC client for %q: %w", conf.GRPCAddr, err)
	}

	authz := NewOpenFGAAuthorizerWithClient(openfgav1.NewOpenFGAServiceClient(conn), conf, logger)
	authz.conn = conn
	return authz, nil
}

// NewOpenFGAAuthorizerWithClient builds an OpenFGAAuthorizer around an existing gRPC client
// (e.g. a bufconn-backed in-process server in tests).
func NewOpenFGAAuthorizerWithClient(
	client openfgav1.OpenFGAServiceClient,
	conf OpenFGAConfig,
	logger *slog.Logger,
) *OpenFGAAuthorizer {
	if logger == nil {
		logger = slog.Default()
	}
	rpcTimeout := conf.RPCTimeout
	if rpcTimeout <= 0 {
		rpcTimeout = defaultOpenFGARPCTimeout
	}
	nowFn := conf.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	var decisionCache *hot.HotCache[string, bool]
	if !conf.DisableCache {
		ttl := conf.CacheTTL
		if ttl <= 0 {
			ttl = defaultOpenFGACacheTTL
		}
		capacity := conf.CacheCapacity
		if capacity <= 0 {
			capacity = defaultOpenFGACacheCapacity
		}
		decisionCache = hot.NewHotCache[string, bool](hot.WTinyLFU, capacity).
			WithTTL(ttl).
			WithJanitor().
			Build()
	}

	return &OpenFGAAuthorizer{
		client:     client,
		storeID:    conf.StoreID,
		modelID:    conf.ModelID,
		apiToken:   conf.APIToken,
		rpcTimeout: rpcTimeout,
		cache:      decisionCache,
		now:        nowFn,
		logger:     logger,
	}
}

// Shutdown stops the cache janitor and closes the underlying gRPC connection.
// Implements samber/do's Shutdowner interface for graceful lifecycle cleanup.
func (a *OpenFGAAuthorizer) Shutdown() error {
	if a.cache != nil {
		a.cache.StopJanitor()
	}
	if a.conn != nil {
		return a.conn.Close()
	}
	return nil
}

// CanViewStudy reports whether the principal has "view" permission on study:<studyID>.
func (a *OpenFGAAuthorizer) CanViewStudy(ctx context.Context, p Principal, studyID string) bool {
	if p.Subject == "" || studyID == "" {
		return false
	}
	allowed, _ := a.check(ctx, formatUser(p.Subject), relationView, formatStudy(studyID))
	return allowed
}

// CanViewParticipant reports whether the principal has "view" permission on either
// site:<studyID>/<site> (study admin / site coordinator / monitor) or
// participant:<studyID>/<participantID> (participant self-access).
func (a *OpenFGAAuthorizer) CanViewParticipant(ctx context.Context, p Principal, res ParticipantResource) bool {
	if p.Subject == "" || res.StudyID == "" {
		return false
	}
	user := formatUser(p.Subject)
	if res.Site != "" {
		allowed, err := a.check(ctx, user, relationView, formatSite(res.StudyID, res.Site))
		if allowed {
			return true
		}
		if err != nil {
			// Fail closed immediately on OpenFGA transport/RPC errors rather than issuing a second RPC.
			return false
		}
	}
	if res.ParticipantID != "" {
		allowed, _ := a.check(ctx, user, relationView, formatParticipant(res.StudyID, res.ParticipantID))
		return allowed
	}
	return false
}

func (a *OpenFGAAuthorizer) check(ctx context.Context, user, relation, object string) (bool, error) {
	cacheKey := user + "|" + relation + "|" + object
	if a.cache != nil {
		if allowed, found, err := a.cache.Get(cacheKey); err == nil && found {
			return allowed, nil
		}
	}

	// Singleflight collapses concurrent identical checks (e.g. DDoS burst with a valid cookie)
	// into a single gRPC round-trip.
	val, err, _ := a.sf.Do(cacheKey, func() (any, error) {
		if a.cache != nil {
			if allowed, found, err := a.cache.Get(cacheKey); err == nil && found {
				return allowed, nil
			}
		}

		allowed, rpcErr := a.checkRPC(ctx, user, relation, object)
		if rpcErr != nil {
			return false, rpcErr
		}
		if a.cache != nil {
			a.cache.Set(cacheKey, allowed)
		}
		return allowed, nil
	})
	if err != nil {
		a.logger.WarnContext(ctx, "openfga check failed (fail-closed)",
			slog.String("user", user),
			slog.String("relation", relation),
			slog.String("object", object),
			slog.String("error", err.Error()),
		)
		return false, err
	}
	allowed, ok := val.(bool)
	return ok && allowed, nil
}

func (a *OpenFGAAuthorizer) checkRPC(ctx context.Context, user, relation, object string) (bool, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, a.rpcTimeout)
	defer cancel()

	if a.apiToken != "" {
		rpcCtx = metadata.AppendToOutgoingContext(rpcCtx, "authorization", "Bearer "+a.apiToken)
	}

	abacCtx, err := structpb.NewStruct(map[string]any{
		"current_time": a.now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return false, fmt.Errorf("build ABAC context: %w", err)
	}

	resp, err := a.client.Check(rpcCtx, &openfgav1.CheckRequest{
		StoreId:              a.storeID,
		AuthorizationModelId: a.modelID,
		TupleKey: &openfgav1.CheckRequestTupleKey{
			User:     user,
			Relation: relation,
			Object:   object,
		},
		Context: abacCtx,
	})
	if err != nil {
		return false, err
	}
	return resp.GetAllowed(), nil
}

func formatUser(subject string) string {
	if strings.HasPrefix(subject, "user:") {
		return subject
	}
	return "user:" + subject
}

func formatStudy(studyID string) string {
	return "study:" + studyID
}

func formatSite(studyID, site string) string {
	// OpenFGA object IDs forbid whitespace (regex: ^[^\s]{2,256}$), so normalize e.g. "Site 1" -> "site-1".
	slug := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(site))), "-")
	return "site:" + studyID + "/" + slug
}

func formatParticipant(studyID, participantID string) string {
	return "participant:" + studyID + "/" + strings.TrimSpace(participantID)
}
