package httpapi

import (
	"net/http"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// background runs h's model calls as background work (#1212): a plan search
// leaves one model slot free, so a check started meanwhile is not queued
// behind every move. Background slots are shared fairly between visitors
// (#1345), keyed by the visitor's owner hash: signed-out visitors at one
// venue share an address, not a visitor ID. Without one, the client key.
func (a *api) background(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who := ownerOf(r)
		if who == "" {
			who = a.clientKey(r)
		}
		h(w, r.WithContext(llm.BackgroundFor(r.Context(), who)))
	}
}
