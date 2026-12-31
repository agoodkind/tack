package cli

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

// FlagOperatorSource resolves an operator from the global operator flags.
type FlagOperatorSource struct {
	// Factory provides the parsed global operator flags.
	Factory *Factory
}

// Resolve parses the operator flags and returns the asserted principal.
//
// The operator supplies a UUID and an email address to identify the actor.
//
//	OperatorPrincipal{Email: "operator@example.org"}
func (s FlagOperatorSource) Resolve(ctx context.Context) (audit.OperatorPrincipal, error) {
	if s.Factory == nil {
		err := errOperatorFlagSourceHasNoFactory
		slog.ErrorContext(ctx, "operator.flag.factory_missing", slog.String("err", err.Error()))

		return audit.OperatorPrincipal{}, err
	}

	operatorID, email, name := s.Factory.Operator()
	operatorID = strings.TrimSpace(operatorID)
	if operatorID == "" {
		err := errMissingOperatorID
		slog.ErrorContext(ctx, "operator.flag.id_missing", slog.String("err", err.Error()))

		return audit.OperatorPrincipal{}, err
	}

	identifier, err := uuid.Parse(operatorID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"operator.flag.id_invalid",
			slog.String("operator_id", operatorID),
			slog.String("err", err.Error()),
		)

		return audit.OperatorPrincipal{}, fmt.Errorf("parse operator-id %q: %w", operatorID, err)
	}

	// The all-zeros UUID parses cleanly and names nobody. Recording it would
	// put a row in the ledger with no attributable actor, which is the one
	// thing an operator identity exists to prevent.
	if identifier == uuid.Nil {
		err := errNilOperatorID
		slog.ErrorContext(ctx, "operator.flag.id_nil", slog.String("err", err.Error()))

		return audit.OperatorPrincipal{}, err
	}

	trimmedEmail := strings.TrimSpace(email)
	if trimmedEmail == "" {
		err := errMissingOperatorEmail
		slog.ErrorContext(ctx, "operator.flag.email_missing", slog.String("err", err.Error()))

		return audit.OperatorPrincipal{}, err
	}

	return audit.OperatorPrincipal{
		ID:     identifier,
		Email:  trimmedEmail,
		Name:   strings.TrimSpace(name),
		Source: "flag",

		Kind:       "",
		SessionID:  "",
		OnBehalfOf: nil,
	}, nil
}

// selectingOperatorSource picks the service source when a service name was
// supplied, the flag source when the operator supplied an id, and the git
// config source otherwise. A command given both a service name and an operator
// id records the service as the actor and the flag operator as the accountable
// operator in OnBehalfOf; that pairing also needs a session id, and the flag
// operator still needs a non-nil id and an email. A session id without a
// service name refuses, because only an agent running as a service has a
// session to record.
type selectingOperatorSource struct {
	factory *Factory
}

// NewOperatorSource returns the identity source for the command line.
//
// It chooses between the flags and the local git config when Resolve is
// called, not when it is constructed. The root command is built before
// cobra parses anything, so a choice made at construction would always see
// empty flags and would silently ignore an operator who passed one.
//
//	selectingOperatorSource{}
func NewOperatorSource(f *Factory) selectingOperatorSource {
	return selectingOperatorSource{factory: f}
}

func (s selectingOperatorSource) Resolve(ctx context.Context) (audit.OperatorPrincipal, error) {
	if s.factory == nil {
		return GitConfigOperatorSource{}.Resolve(ctx)
	}

	operatorID, _, _ := s.factory.Operator()
	hasOperatorID := strings.TrimSpace(operatorID) != ""
	hasServiceName := strings.TrimSpace(s.factory.OperatorService()) != ""
	hasSession := strings.TrimSpace(s.factory.OperatorSession()) != ""
	if hasSession && !hasServiceName {
		err := errSessionWithoutService
		slog.ErrorContext(
			ctx,
			"operator.select.session_without_service",
			slog.String("err", err.Error()),
		)

		return audit.OperatorPrincipal{}, err
	}

	if hasServiceName && hasOperatorID {
		return s.resolveServiceOnBehalfOf(ctx)
	}

	if hasServiceName {
		return ServiceOperatorSource{Factory: s.factory}.Resolve(ctx)
	}

	if hasOperatorID {
		return FlagOperatorSource{Factory: s.factory}.Resolve(ctx)
	}

	return GitConfigOperatorSource{}.Resolve(ctx)
}

// resolveServiceOnBehalfOf returns the service principal with the flag
// operator recorded as the accountable operator. No act-as grant exists for
// this pairing, so GrantID is the nil UUID, and the command fills Reason where
// it takes one. An empty session refuses: the agent action records its session.
func (s selectingOperatorSource) resolveServiceOnBehalfOf(
	ctx context.Context,
) (audit.OperatorPrincipal, error) {
	if strings.TrimSpace(s.factory.OperatorSession()) == "" {
		err := errMissingAgentSession
		slog.ErrorContext(
			ctx,
			"operator.select.on_behalf_of_without_session",
			slog.String("err", err.Error()),
		)

		return audit.OperatorPrincipal{}, err
	}

	principal, err := ServiceOperatorSource{Factory: s.factory}.Resolve(ctx)
	if err != nil {
		return audit.OperatorPrincipal{}, err
	}

	accountable, err := FlagOperatorSource{Factory: s.factory}.Resolve(ctx)
	if err != nil {
		return audit.OperatorPrincipal{}, err
	}

	principal.OnBehalfOf = &audit.ActProvenance{
		OperatorID:    accountable.ID,
		OperatorEmail: accountable.Email,
		GrantID:       uuid.Nil,
		Reason:        "",

		AgentName:      "",
		AgentID:        uuid.UUID{},
		AgentSessionID: "",
	}

	return principal, nil
}
