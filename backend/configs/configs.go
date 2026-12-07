// Package cfg provides configuration structures for the REST server.
package cfg

import "time"

// Timeouts wraps HTTP server timeout settings.
type Timeouts struct {
	ReadHeader time.Duration `long:"read-header" env:"READ_HEADER" default:"5s" description:"timeout to read request headers (Slowloris defense)"`
	Read       time.Duration `long:"read" env:"READ" default:"10s" description:"read the full request server timeout"`
	Write      time.Duration `long:"write" env:"WRITE" default:"15s" description:"write server timeout"`
	Idle       time.Duration `long:"idle" env:"IDLE" default:"30s" description:"idle server timeout"`
	Handler    time.Duration `long:"handler" env:"HANDLER" default:"10s" description:"per-request handler execution deadline"`
}

// Cors wraps CORS settings.
type Cors struct {
	// nolint:staticcheck // go-flags uses multiple default tags for slice defaults
	AllowedOrigins []string `long:"allowed-origins" env:"ALLOWED_ORIGINS" default:"http://localhost:*" default:"http://127.0.0.1:*" description:"Allowed CORS origins"`
	// nolint:staticcheck
	AllowedMethods []string `long:"allowed-methods" env:"ALLOWED_METHODS" default:"GET" default:"OPTIONS" description:"Allowed CORS HTTP methods"`
	// nolint:staticcheck
	AllowedHeaders []string `long:"allowed-headers" env:"ALLOWED_HEADERS" default:"Accept" default:"Content-Type" default:"X-CSRF-Token" default:"Cache-Control" default:"Pragma" description:"Allowed CORS request headers"`
}

// AppInfo holds general application metadata for headers and logs.
type AppInfo struct {
	Name    string `long:"name" env:"NAME" description:"server name (defaults to build-time app name)"`
	Author  string `long:"author" env:"AUTHOR" default:"STUDY-PORTAL" description:"author"`
	Version string `long:"version" env:"VERSION" description:"version (defaults to build-time revision)"`
}

// Limits wraps concurrency and per-client rate limit settings.
type Limits struct {
	MaxRequestsPerUser        float64       `long:"max-requests-per-user" env:"MAX_REQUESTS_PER_USER" default:"100" description:"sustained requests per second per client IP (0 disables rate limiting)"`
	MaxBurstPerUser           int           `long:"max-burst-per-user" env:"MAX_BURST_PER_USER" default:"500" description:"requests a client IP may send in a burst before the sustained rate applies"`
	MaxRequestsTotalPerMinute int           `long:"max-requests-all" env:"MAX_REQUESTS_ALL" default:"200" description:"max concurrent in-flight requests across all users"`
	MaxBacklog                int           `long:"max-backlog" env:"MAX_BACKLOG" default:"50" description:"max queued requests waiting for a concurrency slot before 503 shedding"`
	BacklogTimeout            time.Duration `long:"backlog-timeout" env:"BACKLOG_TIMEOUT" default:"2s" description:"max time a request waits in the concurrency backlog before 503"`
}

// Auth wraps Go BFF OIDC PKCE + AEAD HttpOnly cookie settings (e.g. ZITADEL).
// Leaving Issuer empty disables authentication (default README mode).
type Auth struct {
	KratosPublicURL  string        `long:"kratos-public-url" env:"KRATOS_PUBLIC_URL" description:"Ory Kratos Public API URL (e.g. http://kratos:4433); empty disables Kratos auth"`
	KetoReadGRPCAddr string        `long:"keto-read-grpc-addr" env:"KETO_READ_GRPC_ADDR" description:"Ory Keto Read gRPC address (e.g. keto:4466); required when KRATOS_PUBLIC_URL is set"`
	Issuer           string        `long:"issuer" env:"ISSUER" description:"OIDC issuer URL (e.g. http://localhost:8085); empty disables OIDC BFF authentication"`
	InternalURL      string        `long:"internal-url" env:"INTERNAL_URL" description:"optional container-internal OIDC base URL (e.g. http://zitadel:8085) preserving Issuer Host header"`
	ClientID         string        `long:"client-id" env:"CLIENT_ID" description:"OIDC client ID for the BFF"`
	ClientSecret     string        `long:"client-secret" env:"CLIENT_SECRET" description:"OIDC client secret for the BFF (optional for PKCE public clients)"`
	RedirectURL      string        `long:"redirect-url" env:"REDIRECT_URL" default:"http://localhost:3000/auth/callback" description:"OIDC callback URL handled by the Go BFF"`
	CookieSecret     string        `long:"cookie-secret" env:"COOKIE_SECRET" description:"32+ byte secret for AEAD-encrypting HttpOnly BFF session cookies"`
	CookieName       string        `long:"cookie-name" env:"COOKIE_NAME" default:"cc_session" description:"name of the HttpOnly BFF session cookie"`
	SessionTTL       time.Duration `long:"session-ttl" env:"SESSION_TTL" default:"15m" description:"lifetime of the locally-verified AEAD session cookie"`
	CookieSecure     bool          `long:"cookie-secure" env:"COOKIE_SECURE" description:"set Secure flag on session cookies (enable in HTTPS production)"`
}

// KratosEnabled reports whether Ory Kratos session authentication is configured.
func (a Auth) KratosEnabled() bool {
	return a.KratosPublicURL != ""
}

// Enabled reports whether OIDC BFF cookie authentication is configured.
func (a Auth) Enabled() bool {
	return a.Issuer != ""
}

// OpenFGA wraps gRPC authorization settings. Leaving GRPCAddr empty keeps AllowAll when Auth is disabled.
type OpenFGA struct {
	GRPCAddr   string        `long:"grpc-addr" env:"GRPC_ADDR" description:"OpenFGA gRPC address (e.g. openfga:8081); empty disables OpenFGA"`
	StoreID    string        `long:"store-id" env:"STORE_ID" description:"OpenFGA store ID"`
	ModelID    string        `long:"model-id" env:"MODEL_ID" description:"optional OpenFGA authorization model ID"`
	APIToken   string        `long:"api-token" env:"API_TOKEN" description:"optional pre-shared API token for OpenFGA gRPC"`
	RPCTimeout time.Duration `long:"rpc-timeout" env:"RPC_TIMEOUT" default:"2s" description:"per-RPC deadline for OpenFGA checks"`
	CacheTTL   time.Duration `long:"cache-ttl" env:"CACHE_TTL" default:"10s" description:"bounded in-memory TTL for OpenFGA check decisions"`
}

// Enabled reports whether OpenFGA gRPC authorization is configured.
func (o OpenFGA) Enabled() bool {
	return o.GRPCAddr != ""
}

// Rest wraps CLI and environment options for the REST server.
type Rest struct {
	Listen      string   `short:"l" long:"listen" env:"LISTEN" default:":8080" description:"listen on host:port"`
	AsOf        string   `long:"as-of" env:"AS_OF" default:"2026-10-21" description:"reference today date in YYYY-MM-DD format"`
	SeedDir     string   `long:"seed-dir" env:"SEED_DIR" default:"../seed" description:"directory containing participants.json and daily.json"`
	DatabaseURL string   `long:"database-url" env:"DATABASE_URL" description:"PostgreSQL DSN for the isolated compliance schema; empty uses in-memory seed files"`
	Auth        Auth     `group:"auth" namespace:"auth" env-namespace:"AUTH"`
	OpenFGA     OpenFGA  `group:"openfga" namespace:"openfga" env-namespace:"OPENFGA"`
	Limits      Limits   `group:"limits" namespace:"limits" env-namespace:"LIMITS"`
	AppInfo     AppInfo  `group:"app" namespace:"app" env-namespace:"APP"`
	Cors        Cors     `group:"cors" namespace:"cors" env-namespace:"CORS"`
	Timeouts    Timeouts `group:"timeouts" namespace:"timeouts" env-namespace:"TIMEOUTS"`
	// TrustedProxies lists reverse-proxy CIDRs whose X-Forwarded-For entries are trusted
	// for client IP resolution (rate limiting and logging). Empty means only the TCP peer is used.
	TrustedProxies []string `long:"trusted-proxies" env:"TRUSTED_PROXIES" env-delim:"," description:"CIDRs of reverse proxies trusted to set X-Forwarded-For (e.g. 10.0.0.0/8)"`
	LogFormat      string   `long:"log-format" env:"LOG_FORMAT" default:"json" description:"log output format: json (default) or text"`
	Dbg            bool     `long:"dbg" env:"DEBUG" description:"debug mode"`
}
