package cli

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

// operatorNamespace seeds the version 5 UUID derived from an operator email,
// which is what gives the same person the same actor id with no registry to
// maintain. Changing it renames every operator in the ledger, so it is fixed
// for the life of the deployment.
var operatorNamespace = uuid.MustParse("0a6f7572-cafe-dead-beef-000000000004")

type gitConfigKey string

const (
	gitConfigKeyName  gitConfigKey = "name"
	gitConfigKeyEmail gitConfigKey = "email"
)

// GitConfigOperatorSource resolves an operator from the local gitconfig file.
type GitConfigOperatorSource struct{}

// Resolve reads user.name and user.email from gitconfig without invoking
// git.
//
// The Git configuration supplies the operator's name and email address.
//
//	OperatorPrincipal{Name: "Sam", Email: "operator@example.org"}
func (GitConfigOperatorSource) Resolve(ctx context.Context) (audit.OperatorPrincipal, error) {
	candidates, err := gitConfigCandidates()
	if err != nil {
		slog.ErrorContext(ctx, "operator.git_config.path_failed", slog.String("err", err.Error()))

		return audit.OperatorPrincipal{}, err
	}

	name, email, read := readGitConfigIdentity(ctx, candidates)
	if read == 0 {
		err := &cliError{
			message: fmt.Sprintf(
				"no readable gitconfig among %d candidate path(s)",
				len(candidates),
			),
		}
		slog.ErrorContext(ctx, "operator.git_config.read_failed", slog.String("err", err.Error()))

		return audit.OperatorPrincipal{}, err
	}

	if email == "" {
		err := errGitconfigHasNoUserEmailSetItOrPassOperatorEmail
		slog.ErrorContext(ctx, "operator.git_config.email_missing", slog.String("err", err.Error()))

		return audit.OperatorPrincipal{}, err
	}

	normalizedEmail := strings.ToLower(email)

	return audit.OperatorPrincipal{
		ID:     uuid.NewSHA1(operatorNamespace, []byte(normalizedEmail)),
		Email:  email,
		Name:   name,
		Source: "git",

		Kind:       "",
		SessionID:  "",
		OnBehalfOf: nil,
	}, nil
}
