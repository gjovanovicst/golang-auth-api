package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"time"
)

// serverHooks lets main expose readiness and worker drain without making the lifecycle
// helper depend on application packages.
type serverHooks struct {
	OnShutdown   func()
	DrainWorkers func(context.Context)
}

// serveHTTP binds addr and serves until ctx is cancelled or the listener fails.
func serveHTTP(ctx context.Context, addr string, handler http.Handler, shutdownTimeout time.Duration, hooks serverHooks) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return serveListener(ctx, listener, handler, shutdownTimeout, hooks)
}

// serveListener runs an explicit http.Server with a bounded graceful shutdown. It is
// separated from serveHTTP so tests can use an ephemeral listener.
func serveListener(ctx context.Context, listener net.Listener, handler http.Handler, shutdownTimeout time.Duration, hooks serverHooks) error {
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(listener)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		log.Printf("[server] shutdown requested; draining (budget %s)", shutdownTimeout)
		if hooks.OnShutdown != nil {
			hooks.OnShutdown()
		}

		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("[server] graceful shutdown timed out: %v; closing remaining connections", err)
			_ = server.Close()
		}
		if hooks.DrainWorkers != nil {
			hooks.DrainWorkers(shutdownCtx)
		}
		return nil
	}
}
