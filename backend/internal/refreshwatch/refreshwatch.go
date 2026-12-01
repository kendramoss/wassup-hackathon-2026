// Package refreshwatch detects a scheduled ruling refresh that did not run.
//
// .github/workflows/refresh.yml is scheduled on the 1st and 15th. When it
// changes anything it pushes branch refresh/<date> and opens an issue titled
// "Ruling refresh <date>: review and pre-register". The watcher runs the day
// after and, if none of those traces (or a live or successful run) exists for
// the expected date, opens one issue. It only reads and opens issues; it never
// starts the refresh.
package refreshwatch

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Issue is the part of a GitHub issue the watcher needs.
type Issue struct {
	Title       string
	PullRequest bool
}

// Run is a workflow run of refresh.yml.
type Run struct {
	Status     string // queued, in_progress, completed
	Conclusion string // success, failure, cancelled, ...
}

// API is the GitHub surface the watcher uses.
type API interface {
	BranchExists(ctx context.Context, name string) (bool, error)
	// IssuesSince lists issues of any state created on or after day.
	IssuesSince(ctx context.Context, day string) ([]Issue, error)
	// RunsOn lists refresh.yml runs created on day (UTC).
	RunsOn(ctx context.Context, day string) ([]Run, error)
	CreateIssue(ctx context.Context, title, body string) error
}

// ExpectedDate returns the refresh date a watcher run on now should check:
// the 1st when it is the 2nd, the 15th when it is the 16th (UTC).
func ExpectedDate(now time.Time) (string, error) {
	now = now.UTC()
	switch now.Day() {
	case 2:
		return now.Format("2006-01") + "-01", nil
	case 16:
		return now.Format("2006-01") + "-15", nil
	}
	return "", fmt.Errorf("refreshwatch: %s is not the 2nd or 16th; pass the date explicitly", now.Format("2006-01-02"))
}

// ValidDate reports whether s is a refresh date (YYYY-MM-DD, the 1st or 15th).
func ValidDate(s string) bool {
	t, err := time.Parse("2006-01-02", s)
	return err == nil && (t.Day() == 1 || t.Day() == 15)
}

// Titles used by the refresh job and by this watcher.
func RefreshIssuePrefix(date string) string { return "Ruling refresh " + date + ":" }
func MissedIssueTitle(date string) string   { return "Ruling refresh missed: " + date }

// Outcome says what Check found.
type Outcome string

const (
	Found   Outcome = "found"   // a branch, issue or run for the date exists
	Opened  Outcome = "opened"  // nothing found; a missed-run issue was opened
	Already Outcome = "already" // nothing found; a missed-run issue already exists
)

// Result describes a Check.
type Result struct {
	Outcome Outcome
	Reason  string
}

// Check looks for the refresh for date and opens one missed-run issue if
// there is none. Any API error is returned without opening an issue, so an
// outage never produces a false alarm.
func Check(ctx context.Context, api API, repo, date string) (Result, error) {
	if !ValidDate(date) {
		return Result{}, fmt.Errorf("refreshwatch: %q is not a refresh date (YYYY-MM-DD, 1st or 15th)", date)
	}
	branch := "refresh/" + date
	ok, err := api.BranchExists(ctx, branch)
	if err != nil {
		return Result{}, fmt.Errorf("check branch %s: %w", branch, err)
	}
	if ok {
		return Result{Found, "branch " + branch}, nil
	}

	issues, err := api.IssuesSince(ctx, date)
	if err != nil {
		return Result{}, fmt.Errorf("list issues: %w", err)
	}
	for _, i := range issues {
		if !i.PullRequest && strings.HasPrefix(i.Title, RefreshIssuePrefix(date)) {
			return Result{Found, "issue " + i.Title}, nil
		}
	}

	// A run that finished without changes pushes nothing; a run still going
	// has not failed. Failed or cancelled runs do not count as a refresh.
	runs, err := api.RunsOn(ctx, date)
	if err != nil {
		return Result{}, fmt.Errorf("list runs: %w", err)
	}
	for _, r := range runs {
		if r.Status != "completed" || r.Conclusion == "success" {
			return Result{Found, "workflow run (" + r.Status + ")"}, nil
		}
	}

	title := MissedIssueTitle(date)
	for _, i := range issues {
		if !i.PullRequest && i.Title == title {
			return Result{Already, "issue " + title}, nil
		}
	}
	body := fmt.Sprintf("The scheduled ruling refresh for %s left no branch `%s`, no issue titled \"%s ...\" and no successful run of `refresh.yml`.\n\n"+
		"Open https://github.com/%s/actions/workflows/refresh.yml to see whether it ran, then start it with Run workflow if needed (docs/REFRESH.md). "+
		"Close this issue once the refresh is done; it will not be opened again for this date.",
		date, branch, RefreshIssuePrefix(date), repo)
	if err := api.CreateIssue(ctx, title, body); err != nil {
		return Result{}, fmt.Errorf("open issue: %w", err)
	}
	return Result{Opened, "no branch, issue or run for " + date}, nil
}
