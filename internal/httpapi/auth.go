package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/azycr4yy/payment_ledger_go/internal/store"
)

// callerKey is the private key under which requireAuth stores the caller's
// user id in the request context.
type callerKey struct{}

// requireAuth wraps a handler: it runs first, checks the
// "Authorization: Bearer <api key>" header, and only calls the handler if
// the key belongs to a user. The handler then reads that user with callerID.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			unauthorized(w)
			return
		}
		userID, err := s.store.UserIDForKey(r.Context(), key)
		if errors.Is(err, store.ErrInvalidAPIKey) {
			unauthorized(w)
			return
		} else if err != nil {
			log.Printf("auth lookup: %v", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		ctx := context.WithValue(r.Context(), callerKey{}, userID)
		next(w, r.WithContext(ctx))
	}
}

// callerID returns the authenticated user's id. Only valid inside handlers
// wrapped by requireAuth.
func callerID(r *http.Request) int64 {
	return r.Context().Value(callerKey{}).(int64)
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "missing or invalid API key")
}
