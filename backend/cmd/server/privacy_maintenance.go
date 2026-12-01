package main

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
	"log/slog"
	"time"
)

func privacyMaintenance(ctx context.Context, rt *enforce.Runtime, logger *slog.Logger) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			sweep, cancel := context.WithTimeout(ctx, 15*time.Second)
			if _, err := rt.Service().SweepLeases(sweep); err != nil && sweep.Err() == nil {
				logger.WarnContext(sweep, "privacy maintenance unavailable", "err", logsafe.Err(err))
			}
			if auth, ok := rt.CallerAuthorizer().(*workflow.Authority); ok {
				if _, err := auth.SweepExpiredPending(sweep, 100); err != nil && sweep.Err() == nil {
					logger.WarnContext(sweep, "privacy maintenance unavailable", "err", logsafe.Err(err))
				}
			}
			cancel()
		}
	}
}
