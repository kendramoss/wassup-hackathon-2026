package httpapi

import (
	"net/http"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// background runs h's model calls as background work (#1212): a plan search
// leaves one model slot free, so a check started meanwhile is not queued
// behind every move.
func background(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(w, r.WithContext(llm.Background(r.Context())))
	}
}
