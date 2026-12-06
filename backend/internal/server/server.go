// Package server provides the chi HTTP server, DDoS-hardened middleware pipeline, and route mounting.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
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
	maxHeaderBytes      = 16 * 1024

	defaultReadHeaderTimeout = 5 * time.Second
	defaultReadTimeout       = 10 * time.Second
	defaultWriteTimeout      = 15 * time.Second
	defaultIdleTimeout       = 30 * time.Second
	defaultHandlerTimeout    = 10 * time.Second

	defaultMaxConcurrent  = 200
	defaultMaxBacklog     = 50
	defaultBacklogTimeout = 2 * time.Second

	// rateLimitBucketTTL evicts idle per-IP buckets so unique-IP scans don't grow memory unbounded.
	rateLimitBucketTTL = 10 * time.Minute
	rateLimitedBody    = `{"error":"rate limit exceeded","code":"RATE_LIMITED"}` + "\n"
)

// Server wraps the HTTP server, router configuration, CORS, and DDoS/rate/concurrency limits.
type Server struct {
	listenAddr string
	info       struct {
		App, Author, Version string
	}
	corsOpts cors.Options
	debug    bool
	limits   struct {
		MaxRequestsPerUser float64
		MaxBurstPerUser    int
		MaxConcurrent      int
		MaxBacklog         int
		BacklogTimeout     time.Duration
	}
	timeouts       cfg.Timeouts
	trustedProxies []string
	logger         *slog.Logger
}

// ValidateTrustedProxies checks that every non-blank entry is a valid CIDR prefix (e.g. "10.0.0.0/8").
func ValidateTrustedProxies(proxies []string) error {
	for _, p := range nonBlank(proxies) {
		if _, err := netip.ParsePrefix(p); err != nil {
			return fmt.Errorf("invalid trusted proxy CIDR %q: %w", p, err)
		}
	}
	return nil
}

// nonBlank drops empty entries, which go-flags yields for an empty TRUSTED_PROXIES env var.
func nonBlank(values []string) []string {
	return slices.DeleteFunc(slices.Clone(values), func(v string) bool {
		return strings.TrimSpace(v) == ""
	})
}

// NewServer constructs a configured Server from cfg.Rest options.
func NewServer(opts cfg.Rest, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	maxConcurrent := opts.Limits.MaxRequestsTotalPerMinute
	if maxConcurrent <= 0 {
		maxConcurrent = defaultMaxConcurrent
	}
	maxBacklog := opts.Limits.MaxBacklog
	if maxBacklog <= 0 {
		maxBacklog = defaultMaxBacklog
	}
	backlogTimeout := opts.Limits.BacklogTimeout
	if backlogTimeout <= 0 {
		backlogTimeout = defaultBacklogTimeout
	}

	timeouts := opts.Timeouts
	if timeouts.ReadHeader <= 0 {
		timeouts.ReadHeader = defaultReadHeaderTimeout
	}
	if timeouts.Read <= 0 {
		timeouts.Read = defaultReadTimeout
	}
	if timeouts.Write <= 0 {
		timeouts.Write = defaultWriteTimeout
	}
	if timeouts.Idle <= 0 {
		timeouts.Idle = defaultIdleTimeout
	}
	if timeouts.Handler <= 0 {
		timeouts.Handler = defaultHandlerTimeout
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
		allowedHeaders = []string{"Accept", "Content-Type", "X-CSRF-Token", "Cache-Control", "Pragma"}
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
			MaxRequestsPerUser float64
			MaxBurstPerUser    int
			MaxConcurrent      int
			MaxBacklog         int
			BacklogTimeout     time.Duration
		}{
			MaxRequestsPerUser: opts.Limits.MaxRequestsPerUser,
			MaxBurstPerUser:    opts.Limits.MaxBurstPerUser,
			MaxConcurrent:      maxConcurrent,
			MaxBacklog:         maxBacklog,
			BacklogTimeout:     backlogTimeout,
		},
		timeouts:       timeouts,
		trustedProxies: nonBlank(opts.TrustedProxies),
		logger:         logger,
	}
}

// Run starts the HTTP server and blocks until ctx is canceled or ListenAndServe fails.
func (s *Server) Run(ctx context.Context, extraRoutes ...http.Handler) error {
	s.logger.Info("[INFO] activate rest server", slog.String("listen", s.listenAddr))

	httpSrv := &http.Server{
		Addr:              s.listenAddr,
		Handler:           s.Routes(extraRoutes...),
		ReadHeaderTimeout: s.timeouts.ReadHeader,
		ReadTimeout:       s.timeouts.Read,
		WriteTimeout:      s.timeouts.Write,
		IdleTimeout:       s.timeouts.Idle,
		MaxHeaderBytes:    maxHeaderBytes,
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
// DDoS shedding (ClientIPFromXFF -> per-client-IP rate limit -> concurrency ThrottleBacklog)
// runs BEFORE slog-chi so shed 429/503 floods never saturate stdout logging or downstream auth.
func (s *Server) Routes(extraRoutes ...http.Handler) chi.Router {
	router := chi.NewRouter()

	router.Use(middleware.RequestID)

	// 1. Resolve client IP from X-Forwarded-For ONLY when the TCP peer is a trusted proxy CIDR.
	// Never rewrites r.RemoteAddr; untrusted peers cannot spoof X-Forwarded-For.
	if len(s.trustedProxies) > 0 {
		router.Use(middleware.ClientIPFromXFF(s.trustedProxies...))
	}

	// 2. Per-client-IP rate limiting (uses trusted client IP when behind a trusted proxy,
	// otherwise the raw TCP peer host) so one attacker behind reproxy cannot self-DDoS other users.
	if s.limits.MaxRequestsPerUser > 0 {
		router.Use(s.rateLimitMiddleware(s.newRateLimiter()))
	}

	// 3. Global in-flight concurrency cap + bounded backlog before logging/auth.
	router.Use(middleware.ThrottleBacklog(
		s.limits.MaxConcurrent,
		s.limits.MaxBacklog,
		s.limits.BacklogTimeout,
	))

	// 4. Structured logging, panic recovery, handler deadline, and security headers.
	router.Use(
		slogchi.New(s.logger),
		clientIPLogMiddleware,
		middleware.Recoverer,
		middleware.Timeout(s.timeouts.Handler),
		securityHeadersMiddleware,
		appInfoMiddleware(s.info.App, s.info.Author, s.info.Version),
		middleware.Heartbeat("/ping"),
		middleware.RequestSize(maxRequestBodyBytes),
		cors.Handler(s.corsOpts),
	)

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
// tokens refill per second, up to MaxBurstPerUser.
func (s *Server) newRateLimiter() *limiter.Limiter {
	lmt := tollbooth.NewLimiter(s.limits.MaxRequestsPerUser,
		&limiter.ExpirableOptions{DefaultExpirationTTL: rateLimitBucketTTL})
	if s.limits.MaxBurstPerUser > 0 {
		lmt.SetBurst(s.limits.MaxBurstPerUser)
	}
	return lmt
}

// rateLimitMiddleware enforces the per-client-IP token bucket using the trusted client IP
// from ClientIPFromXFF (if configured) or the TCP peer host from r.RemoteAddr.
func (s *Server) rateLimitMiddleware(lmt *limiter.Limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := clientRateLimitKey(r)
			if httpErr := tollbooth.LimitByKeys(lmt, []string{key}); httpErr != nil {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(httpErr.StatusCode)
				_, _ = w.Write([]byte(rateLimitedBody))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func clientRateLimitKey(r *http.Request) string {
	if ip := middleware.GetClientIP(r.Context()); ip != "" {
		return ip
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

// clientIPLogMiddleware adds the proxy-resolved client IP to the request log line;
// slog-chi's own "ip" attribute stays the TCP peer. It must run after slogchi.New.
func clientIPLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ip := middleware.GetClientIP(r.Context()); ip != "" {
			slogchi.AddCustomAttributes(r, slog.String("client_ip", ip))
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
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
