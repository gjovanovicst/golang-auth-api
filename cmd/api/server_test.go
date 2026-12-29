package main

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeListenerDrainsInFlightRequests(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	handlerStarted := make(chan struct{})
	releaseHandler := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(handlerStarted)
		<-releaseHandler
		w.WriteHeader(http.StatusNoContent)
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	onShutdown := make(chan struct{})
	drained := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- serveListener(ctx, listener, handler, 2*time.Second, serverHooks{
			OnShutdown: func() { close(onShutdown) },
			DrainWorkers: func(context.Context) {
				close(drained)
			},
		})
	}()

	requestDone := make(chan struct{})
	client := &http.Client{Timeout: 2 * time.Second}
	go func() {
		defer close(requestDone)
		req, reqErr := http.NewRequest(http.MethodGet, "http://"+listener.Addr().String()+"/", nil)
		if reqErr != nil {
			return
		}
		resp, reqErr := client.Do(req)
		if reqErr == nil {
			_ = resp.Body.Close()
		}
	}()

	select {
	case <-handlerStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not start")
	}

	cancel()
	select {
	case <-onShutdown:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown hook was not called")
	}

	select {
	case err := <-done:
		t.Fatalf("server returned before in-flight request drained: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(releaseHandler)
	select {
	case <-requestDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight request did not finish")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serveListener: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not finish shutting down")
	}
	select {
	case <-drained:
	case <-time.After(2 * time.Second):
		t.Fatal("worker drain hook was not called")
	}
}
