package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gal-launcher-v2/internal/gateway"
)

func main() {
	gateway.LoadDotEnvFile(".env")
	cfg := gateway.ConfigFromEnv()

	srv, err := gateway.NewServer(cfg)
	if err != nil {
		log.Fatalf("cover-gateway init failed: %v", err)
	}

	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("cover-gateway %s listening on %s (data=%s, cacheTTL=%s, rateLimit=%d/min burst=%d, capabilities=%v)",
		cfg.Version, cfg.ListenAddr, cfg.DataDir, cfg.CacheTTL, cfg.RateLimitRPM, cfg.RateLimitBurst, srv.Capabilities())

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("received %s, shutting down gracefully...", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	case err := <-errCh:
		if err != nil {
			log.Fatalf("server stopped with error: %v", err)
		}
	}
}
