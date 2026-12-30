package user

import (
	"context"

	"github.com/google/uuid"
)

// Repository provides access to user records.
type Repository interface {
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
}
