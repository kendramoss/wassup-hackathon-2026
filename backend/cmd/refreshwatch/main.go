// Command refreshwatch opens an issue when the scheduled ruling refresh for
// the previous 1st or 15th left no trace. Run by .github/workflows/refresh-watch.yml.
//
//	GITHUB_TOKEN=... GITHUB_REPOSITORY=owner/name go run ./cmd/refreshwatch [-date YYYY-MM-DD]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/refreshwatch"
)

func main() {
	date := flag.String("date", "", "refresh date to check (default: derived from today, UTC)")
	flag.Parse()
	repo, token := os.Getenv("GITHUB_REPOSITORY"), os.Getenv("GITHUB_TOKEN")
	if repo == "" || token == "" {
		fmt.Fprintln(os.Stderr, "GITHUB_REPOSITORY and GITHUB_TOKEN are required")
		os.Exit(2)
	}
	if *date == "" {
		d, err := refreshwatch.ExpectedDate(time.Now())
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		*date = d
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := refreshwatch.Check(ctx, &refreshwatch.GitHub{Repo: repo, Token: token}, repo, *date)
	if err != nil {
		fmt.Fprintln(os.Stderr, "refreshwatch:", err)
		os.Exit(1)
	}
	fmt.Printf("%s: %s (%s)\n", *date, res.Outcome, res.Reason)
}
