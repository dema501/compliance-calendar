// Package cfg provides configuration structures for the REST server.
package cfg

import "time"

// Timeouts wraps HTTP server timeout settings.
type Timeouts struct {
	Read  time.Duration `long:"read" env:"READ" default:"60s" description:"read the full request server timeout"`
	Write time.Duration `long:"write" env:"WRITE" default:"30s" description:"write server timeout"`
	Idle  time.Duration `long:"idle" env:"IDLE" default:"30s" description:"idle server timeout"`
}

// Cors wraps CORS settings.
type Cors struct {
	// nolint:staticcheck // go-flags uses multiple default tags for slice defaults
	AllowedOrigins []string `long:"allowed-origins" env:"ALLOWED_ORIGINS" default:"http://localhost:*" default:"http://127.0.0.1:*" description:"Allowed CORS origins"`
	// nolint:staticcheck
	AllowedMethods []string `long:"allowed-methods" env:"ALLOWED_METHODS" default:"GET" default:"OPTIONS" description:"Allowed CORS HTTP methods"`
	// nolint:staticcheck
	AllowedHeaders []string `long:"allowed-headers" env:"ALLOWED_HEADERS" default:"Accept" default:"Authorization" default:"Content-Type" default:"X-CSRF-Token" default:"Cache-Control" default:"Pragma" description:"Allowed CORS request headers"`
}

// AppInfo holds general application metadata for headers and logs.
type AppInfo struct {
	Name    string `long:"name" env:"NAME" description:"server name (defaults to build-time app name)"`
	Author  string `long:"author" env:"AUTHOR" default:"STUDY-PORTAL" description:"author"`
	Version string `long:"version" env:"VERSION" description:"version (defaults to build-time revision)"`
}

// Limits wraps concurrency and per-client rate limit settings.
type Limits struct {
	MaxRequestsPerUser        float64 `long:"max-requests-per-user" env:"MAX_REQUESTS_PER_USER" default:"100" description:"sustained requests per second per client IP (0 disables rate limiting)"`
	MaxBurstPerUser           int     `long:"max-burst-per-user" env:"MAX_BURST_PER_USER" default:"500" description:"requests a client IP may send in a burst before the sustained rate applies"`
	MaxRequestsTotalPerMinute int     `long:"max-requests-all" env:"MAX_REQUESTS_ALL" default:"4000" description:"max concurrent requests across all users"`
}

// Rest wraps CLI and environment options for the REST server.
type Rest struct {
	Listen   string   `short:"l" long:"listen" env:"LISTEN" default:":8080" description:"listen on host:port"`
	AsOf     string   `long:"as-of" env:"AS_OF" default:"2026-10-21" description:"reference today date in YYYY-MM-DD format"`
	SeedDir  string   `long:"seed-dir" env:"SEED_DIR" default:"../seed" description:"directory containing participants.json and daily.json"`
	Limits   Limits   `group:"limits" namespace:"limits" env-namespace:"LIMITS"`
	AppInfo  AppInfo  `group:"app" namespace:"app" env-namespace:"APP"`
	Cors     Cors     `group:"cors" namespace:"cors" env-namespace:"CORS"`
	Timeouts Timeouts `group:"timeouts" namespace:"timeouts" env-namespace:"TIMEOUTS"`
	Dbg      bool     `long:"dbg" env:"DEBUG" description:"debug mode"`
}
