package ui

import (
	"context"
	"net/http"
)

// pagesView is what the «Pages» screen draws: the list of pages, sortable by a gesture. To be filled.
type pagesView struct{}

// pagesFill is the «Pages» screen.
func (s *Server) pagesFill(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	return ErrTooOld
}
