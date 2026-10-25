package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/jessevdk/go-flags"
	"github.com/samber/do/v2"

	cfg "compliance-calendar/configs"
	"compliance-calendar/internal/app"
	"compliance-calendar/internal/server"
)

const appName = "COMPLIANCE-CALENDAR"

var (
	opts     cfg.Rest
	revision = "1.0.0"
)

func main() {
	fmt.Printf("%s %s\n", appName, revision)

	p := flags.NewParser(&opts, flags.PrintErrors|flags.PassDoubleDash|flags.HelpFlag)
	p.SubcommandsOptional = true
	if _, err := p.Parse(); err != nil {
		var flagsErr *flags.Error
		if !errors.As(err, &flagsErr) || flagsErr.Type != flags.ErrHelp {
			slog.Error("[ERROR] params parse error", slog.Any("error", err))
		}
		os.Exit(2)
	}

	if opts.AppInfo.Name == "" {
		opts.AppInfo.Name = appName
	}
	if opts.AppInfo.Version == "" {
		opts.AppInfo.Version = revision
	}

	injector := app.NewInjector(opts)
	defer func() {
		_ = injector.Shutdown()
	}()

	logger := do.MustInvoke[*slog.Logger](injector)
	logger.Debug("[DEBUG] options", slog.Any("opts", opts))

	apiRoutes, err := do.Invoke[http.Handler](injector)
	if err != nil {
		logger.Error("[ERROR] failed to initialize API routes", slog.Any("error", err))
		os.Exit(2)
	}

	srv, err := do.Invoke[*server.Server](injector)
	if err != nil {
		logger.Error("[ERROR] failed to initialize server", slog.Any("error", err))
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.Run(ctx, apiRoutes); err != nil {
		logger.Error("[ERROR] server failed", slog.Any("error", err))
		os.Exit(1)
	}
}
