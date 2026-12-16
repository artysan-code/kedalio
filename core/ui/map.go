package ui

import (
	"context"
	"net/http"
)

// mapView is what the «Map» screen draws around its canvas: the list equivalent, the areas. To be filled.
type mapView struct{}

// mapFill is the «Map» screen: the whole memory in one view.
func (s *Server) mapFill(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	return ErrTooOld
}

// mapData is the graph as JSON for the canvas (the page's own server, one read of the core).
func (s *Server) mapData(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }

// mapEvents is the pages the assistants just read or wrote, for the live pulse, since a cursor.
func (s *Server) mapEvents(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
