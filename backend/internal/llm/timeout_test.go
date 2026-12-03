package llm

import (
	"context"
	"errors"
	"testing"
	"time"
)

type blocking struct{}

func (blocking) Provider() string { return "fake" }

func (blocking) Generate(ctx context.Context, _ Request) (Response, error) {
	<-ctx.Done()
	return Response{}, ctx.Err()
}

func TestAttemptTimeout(t *testing.T) {
	m := WithAttemptTimeout(blocking{}, 50*time.Millisecond)
	start := time.Now()
	_, err := m.Generate(context.Background(), Request{})
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) || !retryable(err) || !fallbackEligible(err) {
		t.Fatalf("err = %v, want a retryable deadline", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("not bounded: %s", time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Generate(ctx, Request{}); errors.Is(err, ErrUnavailable) {
		t.Fatalf("caller cancel reported as unavailable: %v", err)
	}
	if WithAttemptTimeout(blocking{}, 0) != (blocking{}) {
		t.Fatal("zero timeout should leave the model unchanged")
	}
}

func TestFallbackOnUnavailable(t *testing.T) {
	primary := &Fake{Respond: func(Request) (Response, error) { return Response{}, ErrUnavailable }}
	fb := FakeText("ok")
	if _, err := WithFallback(primary, fb, "flash").Generate(context.Background(), Request{Model: "argon"}); err == nil {
		t.Fatal("WithFallback answered a bare unavailable error")
	}
	resp, err := WithFallbackOnUnavailable(primary, fb, "flash").Generate(context.Background(), Request{Model: "argon"})
	if err != nil || resp.RequestedModel != "flash" || resp.Text != "ok" {
		t.Fatalf("resp %+v err %v", resp, err)
	}
	bad := &Fake{Respond: func(Request) (Response, error) { return Response{}, &APIError{StatusCode: 400} }}
	if _, err := WithFallbackOnUnavailable(bad, fb, "flash").Generate(context.Background(), Request{}); err == nil {
		t.Fatal("a 400 fell back")
	}
	if ConfiguredFallbackModel(WithFallbackOnUnavailable(primary, fb, "flash")) != "flash" || WithFallbackOnUnavailable(primary, fb, "") != Model(primary) {
		t.Fatal("configured model")
	}
}
