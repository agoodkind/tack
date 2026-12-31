package ops

import (
	"context"
	"fmt"
	"log/slog"

	search "goodkind.io/tack/adapters/opensearch"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

// verifySearchPhysical checks the mapping, model, topology, alias target, and
// health of index, the serving index that FoundationDB records.
func verifySearchPhysical(
	ctx context.Context,
	adapter *search.Adapter,
	topology config.SearchTopology,
	index string,
) error {
	logger := telemetry.L(ctx)
	info, err := adapter.IndexInfo(ctx, index)
	if err != nil {
		wrapped := fmt.Errorf("read search mapping %s: %w", index, err)
		logger.ErrorContext(
			ctx,
			"search.verify.mapping_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	if info.MappingVersion != search.MappingVersion {
		wrapped := &opsError{
			message: fmt.Sprintf(
				"search mapping version %q does not match %q",
				info.MappingVersion,
				search.MappingVersion,
			),
		}
		logger.ErrorContext(
			ctx,
			"search.verify.mapping_mismatch",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	if info.TokenizerSHA256 != search.PinnedModel.TokenizerDigest {
		wrapped := &opsError{
			message: fmt.Sprintf(
				"search mapping tokenizer SHA-256 %q does not match %q",
				info.TokenizerSHA256,
				search.PinnedModel.TokenizerDigest,
			),
		}
		logger.ErrorContext(
			ctx,
			"search.verify.tokenizer_mismatch",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	if err := adapter.VerifyModel(ctx, info.ModelID); err != nil {
		wrapped := fmt.Errorf("verify search model %s: %w", info.ModelID, err)
		logger.ErrorContext(
			ctx,
			"search.verify.model_failed",
			slog.String("err", wrapped.Error()),
			slog.String("model_id", info.ModelID),
		)

		return wrapped
	}

	if err := verifySearchModelLocal(ctx, adapter, info.ModelID); err != nil {
		return err
	}

	return verifySearchTopology(ctx, adapter, topology, index, info.ModelID)
}
