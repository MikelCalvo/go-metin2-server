package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/minimal"
	"github.com/MikelCalvo/go-metin2-server/internal/observability"
	"github.com/MikelCalvo/go-metin2-server/internal/ops"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

func main() {
	logger, err := observability.NewStartupServiceLogger("authd", os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := observability.ConfigureStartupAccessLogSampler("authd"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := observability.ConfigureStartupAccessLogPathBudgets("authd"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	opsHandler, err := newStartupOpsHandler()
	if err != nil {
		logger.Error("invalid trace exporter configuration", "err", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cfg := config.LoadService("authd", "127.0.0.1:6061", ":11002", "127.0.0.1")
	authFactory, err := minimal.NewAuthSessionFactoryWithValidatedConfig(cfg)
	if err != nil {
		logger.Error("invalid auth runtime configuration", "err", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := service.RunWithOpsHandler(ctx, cfg, logger, authFactory, opsHandler); err != nil {
		logger.Error("service stopped with error", "err", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// newStartupOpsHandler selects the exporter on the same ring that is served.
func newStartupOpsHandler() (*http.ServeMux, error) {
	mux := ops.NewPprofMux("authd")
	if err := applyStartupTraceExporter(mux); err != nil {
		return nil, err
	}
	return mux, nil
}

// Selection is local-only and never exports or reveals a refused value.
func applyStartupTraceExporter(mux *http.ServeMux) error {
	raw := strings.TrimSpace(os.Getenv("METIN2_AUTHD_TRACE_EXPORT_ENDPOINT"))
	if raw == "" {
		return nil
	}
	refused := errors.New("trace exporter configuration refused")
	trace := observability.MountedOpsTrace(mux)
	if trace == nil || trace.Snapshot().Service != "authd" {
		return refused
	}
	exporter := observability.LoopbackTraceExporter{Endpoint: raw}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.Opaque != "" || (u.Path != "" && u.Path != "/" && u.Path != "/v1/traces") || u.RawPath != "" || !exporter.Configured() {
		return refused
	}
	if strings.HasSuffix(u.Host, ":") {
		return refused
	}
	if port := u.Port(); port != "" {
		for _, c := range port {
			if c < '0' || c > '9' {
				return refused
			}
		}
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return refused
		}
	}
	trace.SetExporter(&exporter)
	return nil
}
