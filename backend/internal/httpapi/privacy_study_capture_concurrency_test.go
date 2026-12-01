package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPrivacyGatewaySerializesConcurrentAttemptCapture(t *testing.T) {
	const count = 8
	ready := make(chan struct{}, count)
	release := make(chan struct{})
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { ready <- struct{}{}; <-release; answerGateway(w) })
	var active, total, overlap atomic.Int32
	m.cfg.Capture = func(studyWireAttempt) error {
		if active.Add(1) != 1 {
			overlap.Add(1)
		}
		for i := 0; i < 1000; i++ {
			runtime.Gosched()
		}
		active.Add(-1)
		total.Add(1)
		return nil
	}
	var workers sync.WaitGroup
	workers.Add(count)
	errors := make(chan error, count)
	for i := 0; i < count; i++ {
		go func(i int) {
			defer workers.Done()
			_, err := m.Generate(studyCellContext(context.Background(), fmt.Sprintf("U-D-concurrent-%d/original/0", i)), studyRequest())
			errors <- err
		}(i)
	}
	for i := 0; i < count; i++ {
		<-ready
	}
	close(release)
	workers.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	if total.Load() != count || overlap.Load() != 0 {
		t.Fatalf("concurrent receipt callbacks overlap: count%d overlap%d", total.Load(), overlap.Load())
	}
}
