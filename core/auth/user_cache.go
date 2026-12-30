package auth

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/user"
)

// CachedUsers caches user records by ID for a short lifetime to avoid ledger
// reads when rendering a node's creator or editor. It caches only GetByID;
// GetByEmail serves operator commands. Display-name changes become visible
// after the cached entry expires. Failed reads do not populate the cache.
// CachedUsers does not provide a Create method.
type CachedUsers struct {
	inner    user.Repository
	cache    *entryCache[*user.User]
	lifetime time.Duration
}

// NewCachedUsers wraps inner.
//
// A lifetime of zero or less returns a wrapper that caches nothing.
//
//	30s
func NewCachedUsers(inner user.Repository, lifetime time.Duration, size int) *CachedUsers {
	if size <= 0 {
		size = 1
	}

	return &CachedUsers{inner: inner, cache: newEntryCache[*user.User](size), lifetime: lifetime}
}

// GetByID answers from the cache when it can, and asks inner otherwise.
//
// Callers get their own copy of the record.
//
//	Repository reads: 1
func (c *CachedUsers) GetByID(ctx context.Context, userID uuid.UUID) (*user.User, error) {
	now := clock.Now()
	key := userID.String()
	if c.lifetime > 0 {
		if cached, ok := c.cache.get(key, now); ok {
			record := *cached

			return &record, nil
		}
	}

	record, err := c.inner.GetByID(ctx, userID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"auth.user_read_failed",
			slog.String("user_id", userID.String()),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("get user %s: %w", userID, err)
	}

	if c.lifetime > 0 && record != nil {
		stored := *record
		c.cache.put(key, &stored, now.Add(c.lifetime))
	}

	return record, nil
}

// GetByEmail reads through inner.
//
// Two email lookups make two repository calls.
//
//	Repository calls: 2
func (c *CachedUsers) GetByEmail(ctx context.Context, email string) (*user.User, error) {
	record, err := c.inner.GetByEmail(ctx, email)
	if err != nil {
		slog.ErrorContext(ctx, "auth.user_read_by_email_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("get user by email: %w", err)
	}

	return record, nil
}
