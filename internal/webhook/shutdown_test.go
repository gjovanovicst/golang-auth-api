package webhook

import (
	"context"
	"testing"
	"time"
)

func TestWaitWaitsForTrackedDeliveries(t *testing.T) {
	svc := &Service{workerDone: make(chan struct{})}
	close(svc.workerDone)

	svc.deliveries.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() {
		svc.Wait(ctx)
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("Wait returned while a delivery was still tracked")
	case <-time.After(50 * time.Millisecond):
	}

	svc.deliveries.Done()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait did not return after tracked delivery finished")
	}
}
