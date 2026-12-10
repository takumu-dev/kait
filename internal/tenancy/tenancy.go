// Package tenancy owns tenants and their API keys.
package tenancy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"

	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/tenancy/store"
)

// ErrUnknownKey is the error for a key that is malformed or belongs to no tenant.
var ErrUnknownKey = errors.New("unknown API key")

// A key is "kait_" + an 8-character prefix + "_" + a 32-character secret, all in
// lowercase Crockford base32. Only the prefix and a hash of the whole key are stored.
const (
	keyScheme    = "kait_"
	prefixLen    = 8
	secretLen    = 32
	keyAlphabet  = "0123456789abcdefghjkmnpqrstvwxyz"
	keyLen       = len(keyScheme) + prefixLen + 1 + secretLen
	prefixOffset = len(keyScheme)
)

// Create makes a tenant with its first API key. The key is returned only here.
func Create(ctx context.Context, pool *pgxpool.Pool, name string) (tenant uuid.UUID, key string, err error) {
	prefix, secret := randomText(prefixLen), randomText(secretLen)
	key = keyScheme + prefix + "_" + secret
	hash := sha256.Sum256([]byte(key))
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if tenant, err = q.CreateTenant(ctx, name); err != nil {
			return fmt.Errorf("create tenant: %w", err)
		}
		if err := q.CreateAPIKey(ctx, store.CreateAPIKeyParams{TenantID: tenant, Prefix: prefix, Hash: hash[:]}); err != nil {
			return fmt.Errorf("create API key: %w", err)
		}
		return nil
	})
	if err != nil {
		return uuid.Nil(), "", err
	}
	return tenant, key, nil
}

// Authenticate returns the tenant that owns key, or ErrUnknownKey.
func Authenticate(ctx context.Context, pool *pgxpool.Pool, key string) (uuid.UUID, error) {
	// The hash compare below rejects any other shape; the length check only keeps
	// the prefix slice in range.
	if len(key) != keyLen {
		return uuid.Nil(), ErrUnknownKey
	}
	// Only the prefix goes to Postgres, so only its characters need checking here.
	prefix := key[prefixOffset : prefixOffset+prefixLen]
	if strings.Trim(prefix, keyAlphabet) != "" {
		return uuid.Nil(), ErrUnknownKey
	}
	q := store.New(pool)
	row, err := q.APIKeyByPrefix(ctx, prefix)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil(), ErrUnknownKey
	}
	if err != nil {
		return uuid.Nil(), fmt.Errorf("look up API key: %w", err)
	}
	hash := sha256.Sum256([]byte(key))
	if subtle.ConstantTimeCompare(hash[:], row.Hash) != 1 {
		return uuid.Nil(), ErrUnknownKey
	}
	if err := q.TouchAPIKey(ctx, row.ID); err != nil {
		return uuid.Nil(), fmt.Errorf("record API key use: %w", err)
	}
	return row.TenantID, nil
}

// randomText returns n random characters from keyAlphabet. Each byte gives one
// character; 256 is a multiple of 32, so every character is equally likely.
func randomText(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	for i := range b {
		b[i] = keyAlphabet[b[i]&31]
	}
	return string(b)
}
