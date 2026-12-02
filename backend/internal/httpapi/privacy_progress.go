package httpapi

import (
	"net/http"
	"strings"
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
		w.out.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.out.Write([]byte("event: error\ndata: {\"code\":\"privacy_blocked\",\"message\":\"privacy protection could not safely prepare this result\"}\n\n"))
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
