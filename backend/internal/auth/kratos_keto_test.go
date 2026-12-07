package auth_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	rts "github.com/ory/keto/proto/ory/keto/relation_tuples/v1alpha2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"compliance-calendar/internal/auth"
)

type fakeKetoCheckServer struct {
	rts.UnimplementedCheckServiceServer
	checkFn func(ctx context.Context, req *rts.CheckRequest) (*rts.CheckResponse, error)
}

func (f *fakeKetoCheckServer) Check(ctx context.Context, req *rts.CheckRequest) (*rts.CheckResponse, error) {
	return f.checkFn(ctx, req)
}

func newBufconnKetoClient(t *testing.T, srv *fakeKetoCheckServer) rts.CheckServiceClient {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	grpcSrv := grpc.NewServer()
	rts.RegisterCheckServiceServer(grpcSrv, srv)
	go func() {
		_ = grpcSrv.Serve(lis)
	}()
	t.Cleanup(func() {
		grpcSrv.Stop()
		_ = lis.Close()
	})

	conn, err := grpc.NewClient(
		"passthrough:///bufnet-keto",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	return rts.NewCheckServiceClient(conn)
}

func TestKratosAuthenticator_WhoAmICachingAndFailClosed(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			assert.Equal(t, "/sessions/whoami", r.URL.Path)

			rec := httptest.NewRecorder()
			if r.Header.Get("Cookie") != "ory_kratos_session=valid-sess" {
				rec.WriteHeader(http.StatusUnauthorized)
				return rec.Result(), nil
			}
			rec.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"id":     "sess-123",
				"active": true,
				"identity": map[string]any{
					"id": "user-uuid-1",
					"traits": map[string]any{
						"email": "coordinator@alpha.local",
						"role":  "coordinator",
					},
				},
			})
			return rec.Result(), nil
		}),
	}

	kratosAuth, err := auth.NewKratosAuthenticator(auth.KratosConfig{
		PublicURL:  "http://kratos.test:4433",
		HTTPClient: client,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = kratosAuth.Shutdown() })

	// Missing cookie fails fast without calling Kratos.
	_, err = kratosAuth.Authenticate(context.Background(), httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants", nil))
	assert.ErrorIs(t, err, auth.ErrUnauthenticated)
	assert.Equal(t, int32(0), calls.Load())

	// Valid cookie authenticates and populates Principal.Subject, Role, and SessionID.
	req := httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants", nil)
	req.AddCookie(&http.Cookie{Name: "ory_kratos_session", Value: "valid-sess"})
	p, err := kratosAuth.Authenticate(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, auth.Principal{Subject: "user-uuid-1", Role: "coordinator", SessionID: "sess-123"}, p)
	assert.Equal(t, int32(1), calls.Load())

	// Second request with the same cookie hits the bounded cache (still 1 Kratos call).
	p2, err := kratosAuth.Authenticate(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, p, p2)
	assert.Equal(t, int32(1), calls.Load())
}

func TestKetoAuthorizer_GRPCReBACParticipantSelfAndAuthMeCapabilities(t *testing.T) {
	t.Parallel()

	allowed := map[string]bool{
		"Study|alpha|view|coord-1":                true,
		"Study|alpha|switch_participants|coord-1": true,
		"Site|alpha/site-1|view|coord-1":          true,
		"Study|alpha|view|part-1":                 true,
		"Participant|alpha/A1001|view|part-1":     true,
	}

	srv := &fakeKetoCheckServer{
		checkFn: func(_ context.Context, req *rts.CheckRequest) (*rts.CheckResponse, error) {
			tuple := req.GetTuple()
			key := tuple.GetNamespace() + "|" + tuple.GetObject() + "|" + tuple.GetRelation() + "|" + tuple.GetSubject().GetId()
			return &rts.CheckResponse{Allowed: allowed[key]}, nil
		},
	}

	keto := auth.NewKetoAuthorizerWithClient(newBufconnKetoClient(t, srv), auth.KetoConfig{
		DisableCache: true,
	}, nil)
	t.Cleanup(func() { _ = keto.Shutdown() })

	coord := auth.Principal{Subject: "coord-1", Role: "coordinator"}
	part := auth.Principal{Subject: "part-1", Role: "participant"}

	assert.True(t, keto.CanViewStudy(context.Background(), coord, "alpha"))
	assert.True(t, keto.CanSwitchParticipants(context.Background(), coord, "alpha"))
	assert.True(t, keto.CanViewParticipant(context.Background(), coord, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1001", Site: "Site 1",
	}))
	assert.False(t, keto.CanViewParticipant(context.Background(), coord, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1002", Site: "Site 2",
	}))

	// Participant sees only A1001 (owner), NOT A1002 at Site 1, and cannot switch participants.
	assert.True(t, keto.CanViewStudy(context.Background(), part, "alpha"))
	assert.False(t, keto.CanSwitchParticipants(context.Background(), part, "alpha"))
	assert.True(t, keto.CanViewParticipant(context.Background(), part, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1001", Site: "Site 1",
	}))
	assert.False(t, keto.CanViewParticipant(context.Background(), part, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1002", Site: "Site 1",
	}))

	// GET /api/auth/me exposes Ory Keto's switch_participants capability directly via gRPC.
	meHandler := auth.NewAuthMeHandler(stubAuthFunc(func(_ context.Context, _ *http.Request) (auth.Principal, error) {
		return part, nil
	}), keto)
	rec := httptest.NewRecorder()
	meHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	var body struct {
		Authenticated bool   `json:"authenticated"`
		Subject       string `json:"subject"`
		Role          string `json:"role"`
		Permissions   struct {
			CanSwitchParticipants bool `json:"canSwitchParticipants"`
		} `json:"permissions"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.True(t, body.Authenticated)
	assert.Equal(t, "part-1", body.Subject)
	assert.False(t, body.Permissions.CanSwitchParticipants)
}

func TestKetoAuthorizer_FailClosedOnGRPCError(t *testing.T) {
	t.Parallel()

	srv := &fakeKetoCheckServer{
		checkFn: func(_ context.Context, _ *rts.CheckRequest) (*rts.CheckResponse, error) {
			return nil, status.Error(codes.Unavailable, "keto unavailable")
		},
	}
	keto := auth.NewKetoAuthorizerWithClient(newBufconnKetoClient(t, srv), auth.KetoConfig{
		DisableCache: true,
	}, nil)
	t.Cleanup(func() { _ = keto.Shutdown() })

	p := auth.Principal{Subject: "coord-1"}
	assert.False(t, keto.CanViewStudy(context.Background(), p, "alpha"))
	assert.False(t, keto.CanSwitchParticipants(context.Background(), p, "alpha"))
	assert.False(t, keto.CanViewParticipant(context.Background(), p, auth.ParticipantResource{
		StudyID: "alpha", ParticipantID: "A1001", Site: "Site 1",
	}))
}

type stubAuthFunc func(ctx context.Context, r *http.Request) (auth.Principal, error)

func (f stubAuthFunc) Authenticate(ctx context.Context, r *http.Request) (auth.Principal, error) {
	return f(ctx, r)
}
