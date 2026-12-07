package auth_test

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"compliance-calendar/internal/auth"
)

type fakeOpenFGAServer struct {
	openfgav1.UnimplementedOpenFGAServiceServer

	checkFn func(ctx context.Context, req *openfgav1.CheckRequest) (*openfgav1.CheckResponse, error)
	calls   atomic.Int32
}

func (f *fakeOpenFGAServer) Check(ctx context.Context, req *openfgav1.CheckRequest) (*openfgav1.CheckResponse, error) {
	f.calls.Add(1)
	return f.checkFn(ctx, req)
}

func newBufconnOpenFGAClient(t *testing.T, srv *fakeOpenFGAServer) openfgav1.OpenFGAServiceClient {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	grpcSrv := grpc.NewServer()
	openfgav1.RegisterOpenFGAServiceServer(grpcSrv, srv)

	go func() {
		_ = grpcSrv.Serve(lis)
	}()
	t.Cleanup(func() {
		grpcSrv.Stop()
		_ = lis.Close()
	})

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	return openfgav1.NewOpenFGAServiceClient(conn)
}

func TestOpenFGAAuthorizer_ReBACAndCartesianPrevention(t *testing.T) {
	t.Parallel()

	fixedNow := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)

	// alice is assigned to (alpha, Site 1) and (beta, Site 2) — MUST NOT access (alpha, Site 2).
	allowedTuples := map[string]bool{
		"user:alice|view|study:alpha":       true,
		"user:alice|view|site:alpha/site-1": true,
		"user:alice|view|study:beta":        true,
		"user:alice|view|site:beta/site-2":  true,
	}

	var seenAuthHeader string
	var seenCurrentTime string

	srv := &fakeOpenFGAServer{
		checkFn: func(ctx context.Context, req *openfgav1.CheckRequest) (*openfgav1.CheckResponse, error) {
			if md, ok := metadata.FromIncomingContext(ctx); ok {
				if vals := md.Get("authorization"); len(vals) > 0 {
					seenAuthHeader = vals[0]
				}
			}
			if req.GetContext() != nil {
				seenCurrentTime = req.GetContext().GetFields()["current_time"].GetStringValue()
			}
			assert.Equal(t, "store-123", req.GetStoreId())
			assert.Equal(t, "model-456", req.GetAuthorizationModelId())

			tk := req.GetTupleKey()
			key := tk.GetUser() + "|" + tk.GetRelation() + "|" + tk.GetObject()
			return &openfgav1.CheckResponse{Allowed: allowedTuples[key]}, nil
		},
	}

	client := newBufconnOpenFGAClient(t, srv)
	authorizer := auth.NewOpenFGAAuthorizerWithClient(client, auth.OpenFGAConfig{
		StoreID:      "store-123",
		ModelID:      "model-456",
		APIToken:     "secret-fga-token",
		DisableCache: true,
		Now:          func() time.Time { return fixedNow },
	}, nil)
	t.Cleanup(func() { _ = authorizer.Shutdown() })

	alice := auth.Principal{Subject: "alice", Role: "coordinator"}
	ctx := context.Background()

	assert.True(t, authorizer.CanViewStudy(ctx, alice, "alpha"))
	assert.True(t, authorizer.CanViewParticipant(ctx, alice, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1001", Site: "Site 1",
	}))
	assert.True(t, authorizer.CanViewParticipant(ctx, alice, auth.ParticipantResource{
		StudyID: "beta", ParticipantID: "B2001", Site: "Site 2",
	}))

	// Cartesian-product regression check: alice MUST NOT view Site 2 in study alpha.
	assert.False(t, authorizer.CanViewParticipant(ctx, alice, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1011", Site: "Site 2",
	}))

	assert.Equal(t, "Bearer secret-fga-token", seenAuthHeader)
	assert.Equal(t, "2026-10-21T12:00:00Z", seenCurrentTime)
}

func TestOpenFGAAuthorizer_FailClosedOnEmptyInputAndGRPCError(t *testing.T) {
	t.Parallel()

	var failRPC atomic.Bool
	failRPC.Store(true)

	srv := &fakeOpenFGAServer{
		checkFn: func(_ context.Context, _ *openfgav1.CheckRequest) (*openfgav1.CheckResponse, error) {
			if failRPC.Load() {
				return nil, status.Error(codes.Unavailable, "openfga unavailable")
			}
			return &openfgav1.CheckResponse{Allowed: true}, nil
		},
	}

	client := newBufconnOpenFGAClient(t, srv)
	authorizer := auth.NewOpenFGAAuthorizerWithClient(client, auth.OpenFGAConfig{
		StoreID:  "store-123",
		CacheTTL: 10 * time.Second,
	}, nil)
	t.Cleanup(func() { _ = authorizer.Shutdown() })

	ctx := context.Background()
	res := auth.ParticipantResource{StudyID: "alpha", ParticipantID: "A1001", Site: "Site 1"}

	// Empty inputs short-circuit to false with 0 RPCs.
	assert.False(t, authorizer.CanViewStudy(ctx, auth.Principal{}, "alpha"))
	assert.False(t, authorizer.CanViewParticipant(ctx, auth.Principal{Subject: "alice"}, auth.ParticipantResource{StudyID: "alpha"}))
	assert.Zero(t, srv.calls.Load())

	// gRPC error fails closed (false) and is NOT cached.
	alice := auth.Principal{Subject: "alice"}
	assert.False(t, authorizer.CanViewParticipant(ctx, alice, res))
	assert.Equal(t, int32(1), srv.calls.Load())

	// Once OpenFGA recovers, the next call succeeds instead of serving a cached error.
	failRPC.Store(false)
	assert.True(t, authorizer.CanViewParticipant(ctx, alice, res))
	assert.Equal(t, int32(2), srv.calls.Load())
}

func TestOpenFGAAuthorizer_CacheAndSingleflightDDoSCoalescing(t *testing.T) {
	t.Parallel()

	srv := &fakeOpenFGAServer{
		checkFn: func(_ context.Context, _ *openfgav1.CheckRequest) (*openfgav1.CheckResponse, error) {
			time.Sleep(25 * time.Millisecond)
			return &openfgav1.CheckResponse{Allowed: true}, nil
		},
	}

	client := newBufconnOpenFGAClient(t, srv)
	authorizer := auth.NewOpenFGAAuthorizerWithClient(client, auth.OpenFGAConfig{
		StoreID:  "store-123",
		CacheTTL: 10 * time.Second,
	}, nil)
	t.Cleanup(func() { _ = authorizer.Shutdown() })

	alice := auth.Principal{Subject: "alice"}
	res := auth.ParticipantResource{StudyID: "alpha", ParticipantID: "A1001", Site: "Site 1"}

	// 50 concurrent identical checks must coalesce into a single gRPC RPC.
	const burst = 50
	var wg sync.WaitGroup
	wg.Add(burst)
	for range burst {
		go func() {
			defer wg.Done()
			assert.True(t, authorizer.CanViewParticipant(context.Background(), alice, res))
		}()
	}
	wg.Wait()

	assert.Equal(t, int32(1), srv.calls.Load(), "singleflight + samber/hot cache must collapse burst to 1 gRPC call")

	// Subsequent call within TTL hits cache (still 1 total RPC).
	assert.True(t, authorizer.CanViewParticipant(context.Background(), alice, res))
	assert.Equal(t, int32(1), srv.calls.Load())
}

func TestOpenFGAAuthorizer_ParticipantSelfAccessOnly(t *testing.T) {
	t.Parallel()

	// Participant p1001 has self access on participant:alpha/A1001 ONLY (not site:alpha/site-1 or A1002).
	allowedTuples := map[string]bool{
		"user:p1001|view|study:alpha":             true,
		"user:p1001|view|participant:alpha/A1001": true,
	}

	srv := &fakeOpenFGAServer{
		checkFn: func(_ context.Context, req *openfgav1.CheckRequest) (*openfgav1.CheckResponse, error) {
			tk := req.GetTupleKey()
			key := tk.GetUser() + "|" + tk.GetRelation() + "|" + tk.GetObject()
			return &openfgav1.CheckResponse{Allowed: allowedTuples[key]}, nil
		},
	}

	client := newBufconnOpenFGAClient(t, srv)
	authorizer := auth.NewOpenFGAAuthorizerWithClient(client, auth.OpenFGAConfig{
		StoreID:      "store-123",
		DisableCache: true,
	}, nil)
	t.Cleanup(func() { _ = authorizer.Shutdown() })

	p1001 := auth.Principal{Subject: "p1001", Role: "participant"}
	assert.True(t, authorizer.CanViewStudy(context.Background(), p1001, "alpha"))
	assert.True(t, authorizer.CanViewParticipant(context.Background(), p1001, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1001", Site: "Site 1",
	}))
	assert.False(t, authorizer.CanViewParticipant(context.Background(), p1001, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1002", Site: "Site 1",
	}), "participant role must not see other participants even at the same site")
}
