package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/azycr4yy/payment_ledger_go/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRejectInvalidRequests(t *testing.T) {
	// These requests must fail before the handler reaches the database.
	h := NewServer(nil).Routes()
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/users", `{"name":"A","email":"missing-at"}`, 400},
		{"POST", "/users", `{"name":"A","email":"a@example.org","user_id":1}`, 400},
		{"POST", "/users", "{", 400},
		{"POST", "/accounts", "{}", 401},
		{"GET", "/accounts/1", "", 401},
		{"POST", "/deposits", "{}", 401},
		{"POST", "/transfers", "{}", 401},
		{"GET", "/transfers", "", 405},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.status || (tc.status == 401 && w.Header().Get("WWW-Authenticate") != "Bearer") {
			t.Errorf("%s %s: got %d %v", tc.method, tc.path, w.Code, w.Header())
		}
	}
}

func TestPaymentAPI(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("set DATABASE_URL to a migrated test database")
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h := NewServer(store.New(pool)).Routes()

	type response struct {
		UserID  int64  `json:"user_id"`
		APIKey  string `json:"api_key"`
		Account int64  `json:"acc_no"`
		Journal int64  `json:"journal_id"`
		Balance int64  `json:"balance"`
		Error   string `json:"error"`
		replay  bool
	}
	call := func(method, path, key, idem, body string, want int) response {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		if idem != "" {
			req.Header.Set("Idempotency-Key", idem)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, w.Code, want)
		}
		var r response
		if path != "/healthz" {
			if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
			if want >= 400 && r.Error == "" {
				t.Fatal("missing error message")
			}
		}
		r.replay = w.Header().Get("Idempotent-Replayed") == "true"
		return r
	}
	call("GET", "/healthz", "", "", "", 200)
	signup := func(name string) string {
		body := fmt.Sprintf(`{"email":"%s-%d@example.org","name":"%s"}`, name, time.Now().UnixNano(), name)
		user := call("POST", "/users", "", "", body, 201)
		if user.UserID == 0 || user.APIKey == "" {
			t.Fatal("missing credentials")
		}
		call("POST", "/users", "", "", body, 409)
		return user.APIKey
	}
	alice, bob := signup("alice"), signup("bob")
	open := func(key, currency string) int64 {
		return call("POST", "/accounts", key, "", fmt.Sprintf(`{"currency":%q}`, currency), 201).Account
	}
	a, b, usd := open(alice, "INR"), open(bob, "INR"), open(bob, "USD")
	pathA, pathB := fmt.Sprintf("/accounts/%d", a), fmt.Sprintf("/accounts/%d", b)
	call("GET", pathA, "invalid", "", "", 401)
	call("GET", pathA, bob, "", "", 404)
	deposit := fmt.Sprintf(`{"acc_no":%d,"amount":10000}`, a)
	call("POST", "/deposits", bob, "seed", deposit, 404)
	call("POST", "/deposits", alice, "", deposit, 400)
	first := call("POST", "/deposits", alice, "seed", deposit, 201)
	again := call("POST", "/deposits", alice, "seed", deposit, 201)
	if first.Journal == 0 || first.replay || !again.replay || again.Journal != first.Journal {
		t.Fatal("deposit replay mismatch")
	}
	transfer := func(key, id string, to, amount int64, status int) response {
		t.Helper()
		return call("POST", "/transfers", key, id, fmt.Sprintf(`{"from":%d,"to":%d,"amount":%d}`, a, to, amount), status)
	}
	transfer(bob, "other", b, 100, 404)
	transfer(alice, "", b, 100, 400)
	transfer(alice, strings.Repeat("x", 256), b, 100, 400)
	transfer(alice, "pay", a, 100, 400)
	transfer(alice, "pay", b, 0, 400)
	transfer(alice, "pay", usd, 100, 422)
	transfer(alice, "pay", b, 10001, 422)
	// Failed attempts must roll back the key. Only the committed request claims it.
	sent := transfer(alice, "pay", b, 2500, 201)
	replay := transfer(alice, "pay", b, 2500, 201)
	if sent.Journal == 0 || sent.replay || !replay.replay || sent.Journal != replay.Journal {
		t.Fatal("transfer replay mismatch")
	}
	transfer(alice, "pay", b, 2501, 422)
	if call("GET", pathA, alice, "", "", 200).Balance != 7500 || call("GET", pathB, bob, "", "", 200).Balance != 2500 {
		t.Fatal("unexpected balances after replay")
	}
	var count, net int
	err = pool.QueryRow(t.Context(), "SELECT count(*), sum(amount) FROM postings WHERE journal_id=$1", sent.Journal).Scan(&count, &net)
	if err != nil || count != 2 || net != 0 {
		t.Fatalf("postings=%d net=%d err=%v", count, net, err)
	}
}
