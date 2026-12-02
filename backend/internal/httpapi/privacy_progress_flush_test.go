package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// #1181: a stage frame reaches the client when it is flushed, even through
// the status and audit wrappers, which offer Unwrap but no Flush.
func TestFlushOutReachesTheClientThroughWrappers(t *testing.T) {
	rec := httptest.NewRecorder()
	var w http.ResponseWriter = &auditWriter{ResponseWriter: &statusRecorder{ResponseWriter: rec}, op: &auditOp{closed: true}}
	if _, ok := w.(http.Flusher); ok {
		t.Fatal("the wrapper now has Flush itself; this test no longer covers Unwrap")
	}
	flushOut(w)
	if !rec.Flushed {
		t.Fatal("the stage was not flushed to the client")
	}
}
