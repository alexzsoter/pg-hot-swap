package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/alexzsoter/db-proxy/pkg/admin"
	"github.com/alexzsoter/db-proxy/pkg/proxy"
	"go.uber.org/zap"
)

func main() {
	proxyAddr := flag.String("proxy-addr", ":5432", "PostgreSQL proxy listen address")
	adminAddr := flag.String("admin-addr", ":8080", "HTTP admin API listen address")
	backendAddr := flag.String("backend", "localhost:5432", "Backend PostgreSQL address")
	authToken := flag.String("auth-token", "", "Bearer token for API authentication (required for /pause, /resume, /switch)")
	flag.Parse()
	
	if *authToken == "" {
		fmt.Fprintf(os.Stderr, "Error: -auth-token is required\n")
		fmt.Fprintf(os.Stderr, "Usage: db-proxy -auth-token <postgres_password> ...\n")
		os.Exit(1)
	}

	logger, err := zap.NewProduction()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create logger: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync()

	p := proxy.New(*backendAddr, logger)

	adminAPI := admin.New(p, *authToken, logger)
	go func() {
		if err := adminAPI.Start(*adminAddr); err != nil {
			logger.Fatal("Admin API failed", zap.Error(err))
		}
	}()

	go func() {
		if err := p.Start(*proxyAddr); err != nil {
			logger.Fatal("Proxy failed", zap.Error(err))
		}
	}()

	logger.Info("DB Proxy started",
		zap.String("proxy_addr", *proxyAddr),
		zap.String("admin_addr", *adminAddr),
		zap.String("backend", *backendAddr),
	)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	logger.Info("Shutting down...")
	p.Shutdown()
	adminAPI.Shutdown()
}
