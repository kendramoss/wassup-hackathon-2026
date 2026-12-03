package httpapi

import (
	"net/http"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
)

type privacyOnceWriter struct {
	http.ResponseWriter
	started bool
}

func (w *privacyOnceWriter) WriteHeader(status int) {
	if !w.started {
		w.started = true
		w.ResponseWriter.WriteHeader(status)
	}
}
func (w *privacyOnceWriter) Write(p []byte) (int, error) {
	if !w.started {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(p)
}

type privacyProgress struct {
	a        *api
	r        *http.Request
	out      *privacyOnceWriter
	buf      *privacyBuffer
	streamed bool
	failed   bool
}

func (w *privacyProgress) Header() http.Header { return w.buf.header }
func (w *privacyProgress) WriteHeader(n int)   { w.buf.WriteHeader(n) }
func (w *privacyProgress) Write(p []byte) (int, error) {
	if w.failed {
		return len(p), nil
	}
	return w.buf.Write(p)
}
func (w *privacyProgress) Flush() {
	if w.failed || !strings.Contains(w.buf.header.Get("Content-Type"), "text/event-stream") {
		return
	}
	text := w.buf.body.String()
	cut := strings.LastIndex(text, "\n\n")
	if cut < 0 {
		return
	}
	frame := newPrivacyBuffer()
	for k, v := range w.buf.header {
		frame.header[k] = v
	}
	frame.status = 200
	frame.body.WriteString(text[:cut+2])
	w.buf.body.Reset()
	w.buf.body.WriteString(text[cut+2:])
	w.streamed = true
	if err := w.a.flushPrivacyStream(w.out, w.r, frame); err != nil {
		w.failed = true
		// #1372: say why, and tell "try again later" (privacy_unavailable,
		// retryable) from "this cannot be shown safely" (privacy_blocked).
		// Before, every failure here was privacy_blocked and nothing was
		// logged. The outcome is a fixed, value-free name.
		outcome := confidential.Outcome(err)
		code, retryable := "privacy_unavailable", "true"
		switch outcome {
		case "sanitization_failed", "unsafe_or_unreadable_media", "unknown_or_forged_token":
			code, retryable = "privacy_blocked", "false"
		}
		if w.a.d.Logger != nil {
			w.a.d.Logger.WarnContext(w.r.Context(), "privacy stream frame refused", "request_id", requestRef(w.r.Context()), "code", code, "privacy_outcome", outcome, "err", logsafe.Err(err))
		}
		w.out.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.out.Write([]byte("event: error\ndata: {\"code\":\"" + code + "\",\"message\":\"privacy protection could not safely prepare this result\",\"retryable\":" + retryable + "}\n\n"))
	}
	flushOut(w.out.ResponseWriter)
}

// flushOut sends what is written so far to the client. The writer is wrapped
// (status and audit recorders) and only offers Unwrap, so a type assertion
// never found Flush and every stage waited for the end (#1181).
// ResponseController follows Unwrap.
func flushOut(w http.ResponseWriter) {
	_ = http.NewResponseController(w).Flush()
}
