package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrInvalidAPIKey = errors.New("invalid API key")

// newAPIKey returns a new random key such as "lk_9f3a...". It is 32 random
// bytes (2^256 possibilities), so it cannot be guessed and a fast hash is enough.
func newAPIKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "lk_" + hex.EncodeToString(b), nil
}

// hashAPIKey is what gets stored and looked up. The same key always gives
// the same hash, so a key can be found with WHERE key_hash = $1.
func hashAPIKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// UserIDForKey returns the user an API key belongs to.
func (s *Store) UserIDForKey(ctx context.Context, key string) (int64, error) {
	var userID int64
	err := s.pool.QueryRow(ctx,
		"SELECT user_id FROM api_keys WHERE key_hash = $1", hashAPIKey(key)).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrInvalidAPIKey
	}
	return userID, err
}
