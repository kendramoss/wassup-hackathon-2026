package main

import (
	"context"
	"testing"
	"time"
)

func TestPrivacyMaintenanceStopsWithTheServer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() { privacyMaintenance(ctx, nil, quiet()); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("privacy maintenance outlived server cancellation")
	}
}
