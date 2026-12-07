// Package app wires backend services, repositories, handlers, and the HTTP server
// using github.com/samber/do/v2 dependency injection.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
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
		opts := &slog.HandlerOptions{Level: level}
		if strings.EqualFold(strings.TrimSpace(conf.LogFormat), "text") {
			return slog.New(slog.NewTextHandler(os.Stdout, opts)), nil
		}
		return slog.New(slog.NewJSONHandler(os.Stdout, opts)), nil
	})

	do.Provide(injector, func(i do.Injector) (store.Store, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		if conf.DatabaseURL != "" {
			logger := do.MustInvoke[*slog.Logger](i)
			return store.NewPostgresStore(context.Background(), conf.DatabaseURL, logger)
		}
		return store.NewSeedStore(conf.SeedDir)
	})

	// CookieSessionAuthenticator is resolved only when AUTH_ISSUER is configured.
	// Automatically enforces Secure cookies whenever RedirectURL uses https://.
	do.Provide(injector, func(i do.Injector) (*auth.CookieSessionAuthenticator, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		secureCookie := conf.Auth.CookieSecure || strings.HasPrefix(strings.ToLower(conf.Auth.RedirectURL), "https://")
		return auth.NewCookieSessionAuthenticator(auth.CookieSessionConfig{
			CookieName: conf.Auth.CookieName,
			Secret:     conf.Auth.CookieSecret,
			TTL:        conf.Auth.SessionTTL,
			Secure:     secureCookie,
		})
	})

	// BFFHandler serves /auth/login, /auth/callback, /auth/logout, and /auth/me when AUTH_ISSUER is set.
	do.Provide(injector, func(i do.Injector) (*auth.BFFHandler, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		sessions, err := do.Invoke[*auth.CookieSessionAuthenticator](i)
		if err != nil {
			return nil, err
		}
		logger := do.MustInvoke[*slog.Logger](i)
		secureCookie := conf.Auth.CookieSecure || strings.HasPrefix(strings.ToLower(conf.Auth.RedirectURL), "https://")
		return auth.NewBFFHandler(auth.BFFConfig{
			Issuer:       conf.Auth.Issuer,
			InternalURL:  conf.Auth.InternalURL,
			ClientID:     conf.Auth.ClientID,
			ClientSecret: conf.Auth.ClientSecret,
			RedirectURL:  conf.Auth.RedirectURL,
			SecureCookie: secureCookie,
		}, sessions, logger)
	})

	// Resource-level Authorizer seam: uses OpenFGA over gRPC when OPENFGA_GRPC_ADDR is set.
	// Fails closed if AUTH_ISSUER is enabled without an explicit Authorizer/OpenFGA config.
	do.Provide(injector, func(i do.Injector) (auth.Authorizer, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		if conf.OpenFGA.Enabled() {
			logger := do.MustInvoke[*slog.Logger](i)
			return auth.NewOpenFGAAuthorizer(auth.OpenFGAConfig{
				GRPCAddr:   conf.OpenFGA.GRPCAddr,
				StoreID:    conf.OpenFGA.StoreID,
				ModelID:    conf.OpenFGA.ModelID,
				APIToken:   conf.OpenFGA.APIToken,
				RPCTimeout: conf.OpenFGA.RPCTimeout,
				CacheTTL:   conf.OpenFGA.CacheTTL,
			}, logger)
		}
		if conf.Auth.Enabled() {
			return nil, errors.New("OPENFGA_GRPC_ADDR is required when AUTH_ISSUER is enabled (fail-closed)")
		}
		return auth.AllowAll{}, nil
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

		var handlerOpts []api.Option
		handlerOpts = append(handlerOpts, api.WithAuthorizer(authorizer))
		if conf.Auth.Enabled() {
			sessions, err := do.Invoke[*auth.CookieSessionAuthenticator](i)
			if err != nil {
				return nil, err
			}
			handlerOpts = append(handlerOpts, api.WithAuthenticator(sessions))
			logger.Info("[INFO] BFF HttpOnly cookie auth enabled",
				slog.String("issuer", conf.Auth.Issuer),
				slog.String("cookie", conf.Auth.CookieName),
			)
		}

		return api.NewRestHandler(s, conf.AsOf, logger, handlerOpts...), nil
	})

	do.Provide(injector, func(i do.Injector) (http.Handler, error) {
		conf := do.MustInvoke[cfg.Rest](i)
		h, err := do.Invoke[*api.RestHandler](i)
		if err != nil {
			return nil, err
		}
		if !conf.Auth.Enabled() {
			return h.Routes(), nil
		}
		bff, err := do.Invoke[*auth.BFFHandler](i)
		if err != nil {
			return nil, err
		}
		root := chi.NewRouter()
		root.Mount("/auth", bff.Routes())
		root.Mount("/", h.Routes())
		return root, nil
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
