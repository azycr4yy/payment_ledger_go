package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/azycr4yy/payment_ledger_go/internal/store"
)

type Server struct {
	store *store.Store
}

func NewServer(st *store.Store) *Server {
	return &Server{store: st}
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2500*time.Millisecond)
	defer cancel()
	err := s.store.Ping(ctx)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	// public: you can't have a key before signing up
	mux.HandleFunc("POST /users", s.createUser)
	// everything else needs "Authorization: Bearer <api key>"
	mux.HandleFunc("POST /accounts", s.requireAuth(s.createAccount))
	mux.HandleFunc("GET /accounts/{acc_no}", s.requireAuth(s.getAccount))
	mux.HandleFunc("POST /deposits", s.requireAuth(s.deposit))
	mux.HandleFunc("POST /transfers", s.requireAuth(s.transfer))
	return mux
}
