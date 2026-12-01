package refreshwatch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fake struct {
	branch  bool
	issues  []Issue
	runs    []Run
	err     map[string]error
	created []string
}

func (f *fake) BranchExists(context.Context, string) (bool, error) { return f.branch, f.err["branch"] }
func (f *fake) IssuesSince(context.Context, string) ([]Issue, error) {
	return f.issues, f.err["issues"]
}
func (f *fake) RunsOn(context.Context, string) ([]Run, error) { return f.runs, f.err["runs"] }
func (f *fake) CreateIssue(_ context.Context, title, _ string) error {
	if e := f.err["create"]; e != nil {
		return e
	}
	f.created = append(f.created, title)
	return nil
}

func TestExpectedDate(t *testing.T) {
	cases := map[string]string{"2026-12-02": "2026-12-01", "2026-12-16": "2026-12-15", "2027-01-02": "2027-01-01"}
	for in, want := range cases {
		now, _ := time.Parse("2006-01-02", in)
		got, err := ExpectedDate(now.Add(7 * time.Hour))
		if err != nil || got != want {
			t.Errorf("%s: got %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"2026-12-01", "2026-12-15", "2026-12-17"} {
		now, _ := time.Parse("2006-01-02", in)
		if _, err := ExpectedDate(now); err == nil {
			t.Errorf("%s: want error", in)
		}
	}
}

func TestValidDate(t *testing.T) {
	for s, want := range map[string]bool{"2026-12-01": true, "2026-12-15": true, "2026-12-02": false, "x": false, "": false} {
		if ValidDate(s) != want {
			t.Errorf("ValidDate(%q) != %v", s, want)
		}
	}
}

const d = "2026-12-01"

func TestCheck(t *testing.T) {
	refreshIssue := Issue{Title: "Ruling refresh " + d + ": review and pre-register"}
	cases := []struct {
		name      string
		f         *fake
		want      Outcome
		wantIssue int
	}{
		{"branch present", &fake{branch: true}, Found, 0},
		{"issue present", &fake{issues: []Issue{refreshIssue}}, Found, 0},
		{"successful run without changes", &fake{runs: []Run{{"completed", "success"}}}, Found, 0},
		{"run still going", &fake{runs: []Run{{"in_progress", ""}}}, Found, 0},
		{"missing", &fake{}, Opened, 1},
		{"pull request with same title is not an issue", &fake{issues: []Issue{{Title: refreshIssue.Title, PullRequest: true}}}, Opened, 1},
		{"other date's issue", &fake{issues: []Issue{{Title: "Ruling refresh 2026-11-15: review and pre-register"}}}, Opened, 1},
		{"failed run only", &fake{runs: []Run{{"completed", "failure"}}}, Opened, 1},
		{"missed issue already open", &fake{issues: []Issue{{Title: MissedIssueTitle(d)}}}, Already, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := Check(context.Background(), c.f, "o/r", d)
			if err != nil || res.Outcome != c.want || len(c.f.created) != c.wantIssue {
				t.Fatalf("got %v, %v, created %v; want %s, %d issue", res, err, c.f.created, c.want, c.wantIssue)
			}
			if c.wantIssue == 1 && c.f.created[0] != "Ruling refresh missed: "+d {
				t.Errorf("title %q", c.f.created[0])
			}
		})
	}
}

func TestCheckDedupAcrossRuns(t *testing.T) {
	f := &fake{}
	if res, _ := Check(context.Background(), f, "o/r", d); res.Outcome != Opened {
		t.Fatal(res)
	}
	f.issues = append(f.issues, Issue{Title: f.created[0]})
	if res, _ := Check(context.Background(), f, "o/r", d); res.Outcome != Already || len(f.created) != 1 {
		t.Fatalf("second run opened another issue: %v", f.created)
	}
}

func TestCheckAPIFailureOpensNothing(t *testing.T) {
	boom := errors.New("boom")
	for _, stage := range []string{"branch", "issues", "runs", "create"} {
		f := &fake{err: map[string]error{stage: boom}}
		_, err := Check(context.Background(), f, "o/r", d)
		if !errors.Is(err, boom) {
			t.Errorf("%s: err %v", stage, err)
		}
		if stage != "create" && len(f.created) != 0 {
			t.Errorf("%s: opened an issue on API failure", stage)
		}
	}
}

func TestCheckRejectsBadDate(t *testing.T) {
	if _, err := Check(context.Background(), &fake{}, "o/r", "2026-12-02"); err == nil {
		t.Fatal("want error")
	}
}

func TestGitHubClient(t *testing.T) {
	var posted string
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/git/ref/heads/refresh/"+d, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Error("missing token")
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/repos/o/r/issues", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			posted = r.URL.Path
			w.WriteHeader(201)
			return
		}
		w.Write([]byte(`[{"title":"a"},{"title":"b","pull_request":{}}]`))
	})
	mux.HandleFunc("/repos/o/r/actions/workflows/refresh.yml/runs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("created") != d+".."+d {
			t.Errorf("created=%q", r.URL.Query().Get("created"))
		}
		w.Write([]byte(`{"workflow_runs":[{"status":"completed","conclusion":"success"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	g := &GitHub{BaseURL: srv.URL, Repo: "o/r", Token: "tok"}
	ctx := context.Background()

	if ok, err := g.BranchExists(ctx, "refresh/"+d); ok || err != nil {
		t.Errorf("branch: %v %v", ok, err)
	}
	is, err := g.IssuesSince(ctx, d)
	if err != nil || len(is) != 2 || is[0].PullRequest || !is[1].PullRequest {
		t.Errorf("issues: %v %v", is, err)
	}
	rs, err := g.RunsOn(ctx, d)
	if err != nil || len(rs) != 1 || rs[0].Conclusion != "success" {
		t.Errorf("runs: %v %v", rs, err)
	}
	if err := g.CreateIssue(ctx, "t", "b"); err != nil || posted == "" {
		t.Errorf("create: %v", err)
	}
}

func TestGitHubClientServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	g := &GitHub{BaseURL: srv.URL, Repo: "o/r", Token: "t"}
	// A 5xx must not read as "branch absent": that would raise a false alarm.
	if ok, err := g.BranchExists(context.Background(), "refresh/"+d); err == nil || ok {
		t.Errorf("branch on 503: %v %v", ok, err)
	}
	if _, err := Check(context.Background(), g, "o/r", d); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("check on 503: %v", err)
	}
}

func TestGitHubClient404OnlyMeansMissingForBranch(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	g := &GitHub{BaseURL: srv.URL, Repo: "o/r", Token: "t"}
	ctx := context.Background()
	if ok, err := g.BranchExists(ctx, "refresh/"+d); ok || err != nil {
		t.Errorf("branch 404: %v %v", ok, err)
	}
	if _, err := g.IssuesSince(ctx, d); err == nil {
		t.Error("IssuesSince swallowed 404")
	}
	if _, err := g.RunsOn(ctx, d); err == nil {
		t.Error("RunsOn swallowed 404")
	}
	if err := g.CreateIssue(ctx, "t", "b"); err == nil {
		t.Error("CreateIssue swallowed 404")
	}
	if res, err := Check(ctx, g, "o/r", d); err == nil {
		t.Errorf("Check must fail when the issue list 404s, got %v", res)
	}
}

func TestGitHubClientPagination(t *testing.T) {
	full := "[" + strings.TrimSuffix(strings.Repeat(`{"title":"x"},`, 100), ",") + "]"
	runPages := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/issues", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(full)) })
	mux.HandleFunc("/repos/o/r/actions/workflows/refresh.yml/runs", func(w http.ResponseWriter, r *http.Request) {
		runPages++
		if r.URL.Query().Get("page") == "1" {
			w.Write([]byte(`{"total_count":101,"workflow_runs":[` + strings.TrimSuffix(strings.Repeat(`{"status":"completed","conclusion":"failure"},`, 100), ",") + `]}`))
			return
		}
		w.Write([]byte(`{"total_count":101,"workflow_runs":[{"status":"completed","conclusion":"success"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	g := &GitHub{BaseURL: srv.URL, Repo: "o/r", Token: "t"}
	if _, err := g.IssuesSince(context.Background(), d); err == nil {
		t.Error("issue list exhausting the page cap must fail")
	}
	runs, err := g.RunsOn(context.Background(), d)
	if err != nil || len(runs) != 101 || runs[100].Conclusion != "success" || runPages != 2 {
		t.Errorf("runs: %d %v pages=%d", len(runs), err, runPages)
	}
}
