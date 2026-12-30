package audit

import (
	"context"

	"github.com/google/uuid"
)

type opIDKey struct{}

type operatorPrincipalKey struct{}

// WithOpID attaches the operation identifier that correlates the intent row
// a command writes before it runs with the outcome row it writes after.
//
// Both records share the operation ID.
//
//	intent -> result
func WithOpID(ctx context.Context, opID uuid.UUID) context.Context {
	return context.WithValue(ctx, opIDKey{}, opID)
}

// OpIDFromContext returns the operation identifier that WithOpID attached
// to ctx.
//
// A context without an ID returns a false flag.
//
//	uuid.Nil, false
func OpIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	opID, ok := ctx.Value(opIDKey{}).(uuid.UUID)

	return opID, ok
}

// WithOperatorPrincipal attaches the command operator to ctx.
//
// The operation can identify a service principal.
//
//	OperatorPrincipal{Kind: ActorService}
func WithOperatorPrincipal(ctx context.Context, principal OperatorPrincipal) context.Context {
	return context.WithValue(ctx, operatorPrincipalKey{}, principal)
}

// OperatorPrincipalFromContext returns the command operator attached to
// ctx.
//
// A missing operator yields a false flag.
//
//	OperatorPrincipal{}, false
func OperatorPrincipalFromContext(ctx context.Context) (OperatorPrincipal, bool) {
	principal, ok := ctx.Value(operatorPrincipalKey{}).(OperatorPrincipal)

	return principal, ok
}
