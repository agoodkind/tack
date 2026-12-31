package charts

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/ci/internal/image/release"
)

type releaseImageRefs struct {
	server     string
	audit      string
	ops        string
	openSearch string
}

func resolveReleaseImageRefs(
	ctx context.Context,
	inputs annotateInputs,
) (releaseImageRefs, error) {
	registryClient := release.NewClient(nil, inputs.actor, inputs.token)
	var refs releaseImageRefs

	for _, target := range []struct {
		label  string
		logKey string
		image  string
		dest   *string
	}{
		{
			label:  "server",
			logKey: "charts.server_digest_failed",
			image:  inputs.serverImage,
			dest:   &refs.server,
		},
		{
			label:  "audit consumer",
			logKey: "charts.audit_digest_failed",
			image:  inputs.auditImage,
			dest:   &refs.audit,
		},
		{
			label:  "ops",
			logKey: "charts.ops_digest_failed",
			image:  inputs.opsImage,
			dest:   &refs.ops,
		},
		{
			label:  "opensearch",
			logKey: "charts.opensearch_digest_failed",
			image:  inputs.openSearchImage,
			dest:   &refs.openSearch,
		},
	} {
		digest, err := registryClient.ResolveDigest(ctx, target.image, inputs.commitSHA)
		if err != nil {
			slog.Error(target.logKey, slog.Any("error", err))

			return releaseImageRefs{}, fmt.Errorf("resolve %s image digest: %w", target.label, err)
		}

		*target.dest = target.image + "@" + digest
	}

	return refs, nil
}
