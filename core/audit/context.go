package audit

import (
	"context"

	"github.com/google/uuid"
)

type scopeKey struct{}

type entityKey struct{}

// Scope records resolved request scope. Resolvers update the context's
// shared pointer before the MCP wrapper reads it after the handler returns.
type Scope struct {
	OrgID       uuid.UUID
	WorkspaceID uuid.UUID
	ScopeID     uuid.UUID
	ParentID    uuid.UUID
}

// WithScopeBuilder stores a fresh mutable Scope in ctx for resolvers to
// fill with SetScopeFields and the wrapper to read after the handler.
//
// Resolvers can update the initial empty scope.
//
//	Scope{}
func WithScopeBuilder(ctx context.Context) context.Context {
	return context.WithValue(
		ctx,
		scopeKey{},
		&Scope{
			OrgID:       uuid.Nil,
			WorkspaceID: uuid.Nil,
			ScopeID:     uuid.Nil,
			ParentID:    uuid.Nil,
		},
	)
}

// SetScopeFields applies nonzero fields to the shared Scope.
//
// It preserves existing values for zero inputs and does not change ctx
// without a Scope.
//
//	Scope{}
func SetScopeFields(ctx context.Context, scope Scope) {
	cur, _ := ctx.Value(scopeKey{}).(*Scope)
	if cur == nil {
		return
	}

	if scope.OrgID != uuid.Nil {
		cur.OrgID = scope.OrgID
	}

	if scope.WorkspaceID != uuid.Nil {
		cur.WorkspaceID = scope.WorkspaceID
	}

	if scope.ScopeID != uuid.Nil {
		cur.ScopeID = scope.ScopeID
	}

	if scope.ParentID != uuid.Nil {
		cur.ParentID = scope.ParentID
	}
}

// ScopeFromContext copies the stored Scope or returns its zero value when
// absent.
//
// A missing scope yields the zero value.
//
//	Scope{}
func ScopeFromContext(ctx context.Context) Scope {
	cur, _ := ctx.Value(scopeKey{}).(*Scope)
	if cur == nil {
		return Scope{
			OrgID:       uuid.Nil,
			WorkspaceID: uuid.Nil,
			ScopeID:     uuid.Nil,
			ParentID:    uuid.Nil,
		}
	}

	return *cur
}

// WithEntityBuilder stores a fresh mutable Entity for the handler to update
// before the wrapper reads the resolved target.
//
// The handler starts with an empty entity.
//
//	Entity{}
func WithEntityBuilder(ctx context.Context) context.Context {
	return context.WithValue(
		ctx,
		entityKey{},
		&Entity{
			Type:       "",
			NodeType:   "",
			ID:         uuid.Nil,
			Identifier: "",
			Name:       "",
		},
	)
}

// SetAuditEntity applies nonzero fields to the shared Entity.
//
// It preserves existing values for zero inputs and does not change ctx
// without an Entity.
//
//	Entity{}
func SetAuditEntity(ctx context.Context, entity Entity) {
	current, _ := ctx.Value(entityKey{}).(*Entity)
	if current == nil {
		return
	}

	if entity.Type != "" {
		current.Type = entity.Type
	}

	if entity.NodeType != "" {
		current.NodeType = entity.NodeType
	}

	if entity.ID != uuid.Nil {
		current.ID = entity.ID
	}

	if entity.Identifier != "" {
		current.Identifier = entity.Identifier
	}

	if entity.Name != "" {
		current.Name = entity.Name
	}
}

// EntityFromContext copies the stored Entity or returns its zero value when
// absent.
//
// A missing entity yields the zero value.
//
//	Entity{}
func EntityFromContext(ctx context.Context) Entity {
	current, _ := ctx.Value(entityKey{}).(*Entity)
	if current == nil {
		return Entity{
			Type:       "",
			NodeType:   "",
			ID:         uuid.Nil,
			Identifier: "",
			Name:       "",
		}
	}

	return *current
}
