package httpapi

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/azycr4yy/payment_ledger_go/internal/store"
)

// ---- request bodies ----

type createUserRequest struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type createAccountRequest struct {
	Currency string `json:"currency"` // the owner is the caller, from the API key
}

type depositRequest struct {
	AccNo  int64 `json:"acc_no"`
	Amount int64 `json:"amount"` // minor units
}

type transferRequest struct {
	From   int64 `json:"from"`
	To     int64 `json:"to"`
	Amount int64 `json:"amount"` // minor units
}

// ---- handlers ----

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !strings.Contains(req.Email, "@") || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "a valid email and a name are required")
		return
	}
	userID, apiKey, err := s.store.CreateUser(r.Context(), req.Email, req.Name)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// The only time the key is ever shown: the server keeps just its hash.
	writeJSON(w, http.StatusCreated, map[string]any{"user_id": userID, "api_key": apiKey})
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	var req createAccountRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Currency) == "" {
		writeError(w, http.StatusBadRequest, "currency is required")
		return
	}
	accNo, err := s.store.CreateAccount(r.Context(), callerID(r), req.Currency)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"acc_no": accNo})
}

func (s *Server) getAccount(w http.ResponseWriter, r *http.Request) {
	accNo, err := strconv.ParseInt(r.PathValue("acc_no"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "acc_no must be a number")
		return
	}
	acc, err := s.store.GetAccount(r.Context(), callerID(r), accNo)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, acc)
}

func (s *Server) deposit(w http.ResponseWriter, r *http.Request) {
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	var req depositRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	journalID, replayed, err := s.store.Deposit(r.Context(), callerID(r), key, req.AccNo, req.Amount)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeEntryCreated(w, journalID, replayed)
}

func (s *Server) transfer(w http.ResponseWriter, r *http.Request) {
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	var req transferRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	journalID, replayed, err := s.store.Transfer(r.Context(), callerID(r), key, req.From, req.To, req.Amount)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeEntryCreated(w, journalID, replayed)
}

// ---- helpers ----

// idempotencyKey reads the required Idempotency-Key header. The client
// picks a unique value per intended payment and resends the same value
// on every retry of that payment.
func idempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 255 {
		writeError(w, http.StatusBadRequest, "Idempotency-Key header is required (max 255 characters)")
		return "", false
	}
	return key, true
}

// writeEntryCreated sends the 201 for a deposit or transfer. A replay gets
// the exact same body as the original, plus a header saying so.
func writeEntryCreated(w http.ResponseWriter, journalID int64, replayed bool) {
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"journal_id": journalID})
}

// decodeJSON reads the request body into dst. On failure it writes a 400
// and returns false, so handlers can just `return`.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MiB is plenty
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // a typo like "ammount" is an error, not a silent 0
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// writeStoreError turns a store error into the matching HTTP status.
// Unknown errors become a 500 with a generic message; the real error is
// logged, never sent to the client.
func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInvalidAmount),
		errors.Is(err, store.ErrSameAccount),
		errors.Is(err, store.ErrUnknownCurrency):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrAccountNotFound),
		errors.Is(err, store.ErrUserNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrEmailTaken):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrInsufficientFunds),
		errors.Is(err, store.ErrCurrencyMismatch),
		errors.Is(err, store.ErrSystemAccount),
		errors.Is(err, store.ErrKeyReused):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		log.Printf("internal error: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
