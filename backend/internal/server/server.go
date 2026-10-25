// Package server provides the chi HTTP server, middleware pipeline, and route mounting.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/didip/tollbooth/v8"
	"github.com/didip/tollbooth/v8/limiter"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	slogchi "github.com/samber/slog-chi"

	cfg "compliance-calendar/configs"
)

const (
	maxRequestBodyBytes = 64 * 1024
	// rateLimitBucketTTL evicts idle per-IP token buckets so memory stays bounded.
	rateLimitBucketTTL = time.Hour
	// rateLimitedBody mirrors the API's ErrorResponse JSON contract.
	rateLimitedBody = `{"error":"rate limit exceeded, retry later","code":"RATE_LIMITED"}`
)

// Server wraps the HTTP server, router configuration, CORS, and rate/concurrency limits.
type Server struct {
	listenAddr string
	info       struct {
		App, Author, Version string
	}
	corsOpts cors.Options
	debug    bool
	limits   struct {
		MaxRequestsPerUser        float64
		MaxBurstPerUser           int
		MaxRequestsTotalPerMinute int
	}
	timeouts cfg.Timeouts
	logger   *slog.Logger
}

// NewServer constructs a configured Server from cfg.Rest options.
func NewServer(opts cfg.Rest, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	maxTotal := opts.Limits.MaxRequestsTotalPerMinute
	if maxTotal <= 0 {
		maxTotal = 4000
	}

	allowedOrigins := opts.Cors.AllowedOrigins
	if len(allowedOrigins) == 0 {
		allowedOrigins = []string{"http://localhost:*", "http://127.0.0.1:*"}
	}
	allowedMethods := opts.Cors.AllowedMethods
	if len(allowedMethods) == 0 {
		allowedMethods = []string{"GET", "OPTIONS"}
	}
	allowedHeaders := opts.Cors.AllowedHeaders
	if len(allowedHeaders) == 0 {
		allowedHeaders = []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token", "Cache-Control", "Pragma"}
	}

	return &Server{
		listenAddr: opts.Listen,
		info: struct {
			App, Author, Version string
		}{
			App:     opts.AppInfo.Name,
			Author:  opts.AppInfo.Author,
			Version: opts.AppInfo.Version,
		},
		debug: opts.Dbg,
		corsOpts: cors.Options{
			AllowedOrigins:   allowedOrigins,
			AllowedHeaders:   allowedHeaders,
			AllowedMethods:   allowedMethods,
			ExposedHeaders:   []string{"X-As-Of", "X-Request-Id"},
			AllowCredentials: true,
			Debug:            opts.Dbg,
		},
		limits: struct {
			MaxRequestsPerUser        float64
			MaxBurstPerUser           int
			MaxRequestsTotalPerMinute int
		}{
			MaxRequestsPerUser:        opts.Limits.MaxRequestsPerUser,
			MaxBurstPerUser:           opts.Limits.MaxBurstPerUser,
			MaxRequestsTotalPerMinute: maxTotal,
		},
		timeouts: opts.Timeouts,
		logger:   logger,
	}
}

// Run starts the HTTP server and blocks until ctx is canceled or ListenAndServe fails.
func (s *Server) Run(ctx context.Context, extraRoutes ...http.Handler) error {
	s.logger.Info("[INFO] activate rest server", slog.String("listen", s.listenAddr))

	httpSrv := &http.Server{
		Addr:         s.listenAddr,
		Handler:      s.Routes(extraRoutes...),
		ReadTimeout:  s.timeouts.Read,
		WriteTimeout: s.timeouts.Write,
		IdleTimeout:  s.timeouts.Idle,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("server failed: %w", err)
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

// Routes builds and returns the chi.Router with all configured middlewares and mounted handlers.
func (s *Server) Routes(extraRoutes ...http.Handler) chi.Router {
	router := chi.NewRouter()

	router.Use(middleware.RequestID)
	// Rate limit before RealIP rewrites r.RemoteAddr from client-supplied headers,
	// so the per-IP key is the TCP peer and cannot be spoofed via X-Forwarded-For.
	if s.limits.MaxRequestsPerUser > 0 {
		router.Use(tollbooth.HTTPMiddleware(s.newRateLimiter()))
	}
	router.Use(
		middleware.RealIP,
		slogchi.New(s.logger),
		middleware.Recoverer,
	)
	router.Use(
		middleware.Throttle(s.limits.MaxRequestsTotalPerMinute),
		middleware.Timeout(60*time.Second),
	)
	router.Use(
		appInfoMiddleware(s.info.App, s.info.Author, s.info.Version),
		middleware.Heartbeat("/ping"),
		middleware.RequestSize(maxRequestBodyBytes),
	)
	router.Use(cors.Handler(s.corsOpts))

	for _, extraRoute := range extraRoutes {
		router.Mount("/", extraRoute)
	}

	if s.debug {
		walkFunc := func(method string, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			route = strings.ReplaceAll(route, "/*/", "/")
			s.logger.Debug(fmt.Sprintf("[DEBUG] %s %s", method, route))
			return nil
		}

		if err := chi.Walk(router, walkFunc); err != nil {
			s.logger.Error("[ERROR] Logging err", slog.String("error", err.Error()))
		}
	}

	return router
}

// newRateLimiter builds a per-client-IP token bucket limiter: MaxRequestsPerUser
// tokens refill per second, up to MaxBurstPerUser. Rejections answer 429 with
// the JSON error body.
func (s *Server) newRateLimiter() *limiter.Limiter {
	lmt := tollbooth.NewLimiter(s.limits.MaxRequestsPerUser,
		&limiter.ExpirableOptions{DefaultExpirationTTL: rateLimitBucketTTL})
	lmt.SetIPLookup(limiter.IPLookup{Name: "RemoteAddr"})
	if s.limits.MaxBurstPerUser > 0 {
		lmt.SetBurst(s.limits.MaxBurstPerUser)
	}
	lmt.SetMessageContentType("application/json; charset=utf-8")
	lmt.SetMessage(rateLimitedBody)
	return lmt
}

func appInfoMiddleware(app, author, version string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if app != "" {
				w.Header().Set("App-Name", app)
			}
			if author != "" {
				w.Header().Set("Author", author)
			}
			if version != "" {
				w.Header().Set("App-Version", version)
			}
			next.ServeHTTP(w, r)
		})
	}
}
