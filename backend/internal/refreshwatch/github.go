package refreshwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// GitHub implements API over the REST API.
type GitHub struct {
	BaseURL string // default https://api.github.com
	Repo    string // owner/name
	Token   string
	Client  *http.Client
}

const maxPages = 5

func (g *GitHub) do(ctx context.Context, method, path string, body any, out any) (int, error) {
	base := g.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	c := g.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, fmt.Errorf("%s %s: HTTP %d", method, path, resp.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("%s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

func (g *GitHub) BranchExists(ctx context.Context, name string) (bool, error) {
	code, err := g.do(ctx, "GET", "/repos/"+g.Repo+"/git/ref/heads/"+name, nil, nil)
	if code == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

func (g *GitHub) IssuesSince(ctx context.Context, day string) ([]Issue, error) {
	var all []Issue
	for page := 1; page <= maxPages; page++ {
		q := url.Values{"state": {"all"}, "since": {day + "T00:00:00Z"}, "per_page": {"100"}, "page": {fmt.Sprint(page)}}
		var got []struct {
			Title string          `json:"title"`
			PR    json.RawMessage `json:"pull_request"`
		}
		if _, err := g.do(ctx, "GET", "/repos/"+g.Repo+"/issues?"+q.Encode(), nil, &got); err != nil {
			return nil, err
		}
		for _, i := range got {
			all = append(all, Issue{Title: i.Title, PullRequest: len(i.PR) > 0})
		}
		if len(got) < 100 {
			return all, nil
		}
	}
	return nil, fmt.Errorf("more than %d issues since %s; refusing to decide on a partial list", maxPages*100, day)
}

func (g *GitHub) RunsOn(ctx context.Context, day string) ([]Run, error) {
	var runs []Run
	for page := 1; page <= maxPages; page++ {
		q := url.Values{"created": {day + ".." + day}, "per_page": {"100"}, "page": {fmt.Sprint(page)}}
		var got struct {
			Total int `json:"total_count"`
			Runs  []struct {
				Status     string `json:"status"`
				Conclusion string `json:"conclusion"`
			} `json:"workflow_runs"`
		}
		if _, err := g.do(ctx, "GET", "/repos/"+g.Repo+"/actions/workflows/refresh.yml/runs?"+q.Encode(), nil, &got); err != nil {
			return nil, err
		}
		for _, r := range got.Runs {
			runs = append(runs, Run{Status: r.Status, Conclusion: r.Conclusion})
		}
		if len(runs) >= got.Total || len(got.Runs) == 0 {
			return runs, nil
		}
	}
	return nil, fmt.Errorf("more than %d runs on %s; refusing to decide on a partial list", maxPages*100, day)
}

func (g *GitHub) CreateIssue(ctx context.Context, title, body string) error {
	_, err := g.do(ctx, "POST", "/repos/"+g.Repo+"/issues", map[string]string{"title": title, "body": body}, nil)
	return err
}
