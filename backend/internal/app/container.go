// Package app wires backend services, repositories, handlers, and the HTTP server
// using github.com/samber/do/v2 dependency injection.
package app

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/samber/do/v2"

	cfg "compliance-calendar/configs"
	"compliance-calendar/internal/api"
	"compliance-calendar/internal/auth"
	"compliance-calendar/internal/compliance"
	"compliance-calendar/internal/server"
	"compliance-calendar/internal/store"
)

// NewInjector creates and configures a samber/do v2 DI container for the application.
func NewInjector(opts cfg.Rest) do.Injector {
	injector := do.New()

	do.ProvideValue(injector, opts)

	do.Provide(injector, func(i do.Injector) (*slog.Logger, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		level := slog.LevelInfo
		if conf.Dbg {
			level = slog.LevelDebug
		}
		handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})
		return slog.New(handler), nil
	})

	do.Provide(injector, func(i do.Injector) (store.Store, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		return store.NewSeedStore(conf.SeedDir)
	})

	// Resource-level Authorizer seam: uses OpenFGA over gRPC when OPENFGA_GRPC_ADDR is set,
	// otherwise falls back to AllowAll for the default unauthenticated README mode.
	do.Provide(injector, func(i do.Injector) (auth.Authorizer, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		if !conf.OpenFGA.Enabled() {
			return auth.AllowAll{}, nil
		}
		logger := do.MustInvoke[*slog.Logger](i)
		return auth.NewOpenFGAAuthorizer(auth.OpenFGAConfig{
			GRPCAddr:   conf.OpenFGA.GRPCAddr,
			StoreID:    conf.OpenFGA.StoreID,
			ModelID:    conf.OpenFGA.ModelID,
			APIToken:   conf.OpenFGA.APIToken,
			RPCTimeout: conf.OpenFGA.RPCTimeout,
			CacheTTL:   conf.OpenFGA.CacheTTL,
		}, logger)
	})

	do.Provide(injector, func(i do.Injector) (*api.RestHandler, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		if err := compliance.ValidateDate(conf.AsOf); err != nil {
			return nil, fmt.Errorf("invalid AS_OF date %q: %w", conf.AsOf, err)
		}
		s, err := do.Invoke[store.Store](i)
		if err != nil {
			return nil, err
		}
		authorizer, err := do.Invoke[auth.Authorizer](i)
		if err != nil {
			return nil, err
		}
		logger := do.MustInvoke[*slog.Logger](i)

		return api.NewRestHandler(s, conf.AsOf, logger, api.WithAuthorizer(authorizer)), nil
	})

	do.Provide(injector, func(i do.Injector) (http.Handler, error) {
		h, err := do.Invoke[*api.RestHandler](i)
		if err != nil {
			return nil, err
		}
		return h.Routes(), nil
	})

	do.Provide(injector, func(i do.Injector) (*server.Server, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		if err := server.ValidateTrustedProxies(conf.TrustedProxies); err != nil {
			return nil, err
		}
		logger := do.MustInvoke[*slog.Logger](i)
		return server.NewServer(conf, logger), nil
	})

	return injector
}
