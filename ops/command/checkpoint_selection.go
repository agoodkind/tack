package command

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
)

var errSignerWindow = errors.New(
	"audit signers: pass both --since and --until, or pass --all alone",
)

func (input auditSignersInput) window() (audit.SignerWindow, error) {
	var window audit.SignerWindow
	if input.All {
		if input.Since != "" || input.Until != "" {
			return window, errSignerWindow
		}

		window.All = true

		return window, nil
	}

	if input.Since == "" || input.Until == "" {
		return window, errSignerWindow
	}

	since, err := signerTime("--since", input.Since)
	if err != nil {
		return window, err
	}

	until, err := signerTime("--until", input.Until)
	if err != nil {
		return window, err
	}

	window.Since, window.Until = since, until

	if err := window.Validate(); err != nil {
		slog.Error("audit.signers_invalid_window", slog.Any("err", err))

		return window, fmt.Errorf("check --since and --until: %w", err)
	}

	return window, nil
}

func signerTime(flag, value string) (time.Time, error) {
	timestamp, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		slog.Error("audit.signers_invalid_time", slog.String("flag", flag), slog.Any("err", err))

		return time.Time{}, fmt.Errorf("audit signers: %s must use RFC3339: %w", flag, err)
	}

	return timestamp.UTC(), nil
}

// auditLocalPublicKey loads the public key from the flag or
// AUDIT_SIGNING_KEY_PATH. Require a key to prevent success based only on
// matching signer identifiers.
func auditLocalPublicKey(
	ctx context.Context,
	cfg *config.Config,
	flagValue string,
) (ed25519.PublicKey, error) {
	keyPath := strings.TrimSpace(flagValue)
	if keyPath == "" && cfg != nil {
		keyPath = cfg.AuditSigningKeyPath
	}

	if keyPath == "" {
		slog.ErrorContext(
			ctx,
			"audit.signers_no_key",
			slog.String("err", audit.ErrNoLocalKey.Error()),
		)

		return nil, fmt.Errorf("audit signers: %w", audit.ErrNoLocalKey)
	}

	pub, err := loadAuditPublic(keyPath)
	if err != nil {
		slog.ErrorContext(ctx, "audit.signers_key_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("audit signers: local key: %w", err)
	}

	return pub, nil
}

func auditSignerSet(
	ctx context.Context,
	cfg *config.Config,
	flagValue string,
) (audit.SignerSet, error) {
	raw := strings.TrimSpace(flagValue)
	if raw == "" && cfg != nil {
		raw = cfg.AuditValidSigners
	}

	set, err := audit.ParseSignerSet(raw)
	if err != nil {
		slog.ErrorContext(ctx, "audit.signer_set_invalid", slog.String("err", err.Error()))

		return set, fmt.Errorf("valid signer set: %w", err)
	}

	return set, nil
}
