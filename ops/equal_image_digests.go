package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/moby/moby/client"
)

// inspectImageDigest returns the image's first registry manifest digest.
// An empty result indicates that the daemon does not record a registry digest.
func inspectImageDigest(ctx context.Context, cli *client.Client, ref string) (string, error) {
	insp, err := cli.ImageInspect(ctx, ref)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.deploy.image.inspect_failed",
			slog.String("ref", ref),
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("inspect %s: %w", ref, err)
	}

	for _, rd := range insp.RepoDigests {
		_, after, ok := strings.Cut(rd, "@")
		if ok {
			return after, nil
		}
	}

	return "", nil
}

// containerImageDigest returns the running container's manifest digest. The
// inspect response's Image field contains an image:tag reference or sha256
// digest. The function inspects the image again when it needs a digest for a
// tag.
func containerImageDigest(ctx context.Context, cli *client.Client, name string) (string, error) {
	insp, err := cli.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.deploy.verify.container_inspect_failed",
			slog.String("name", name),
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("container inspect %s: %w", name, err)
	}

	imageRef := strings.TrimSpace(insp.Container.Image)
	if imageRef == "" {
		return "", &opsError{message: fmt.Sprintf("container %s has empty image reference", name)}
	}

	if strings.HasPrefix(imageRef, "sha256:") {
		return imageRef, nil
	}

	digest, err := inspectImageDigest(ctx, cli, imageRef)
	if err != nil {
		return "", err
	}

	if digest != "" {
		return digest, nil
	}

	imgInsp, err := cli.ImageInspect(ctx, imageRef)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.deploy.verify.image_inspect_failed",
			slog.String("ref", imageRef),
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("image inspect %s: %w", imageRef, err)
	}

	return imgInsp.ID, nil
}

// compareDigests compares canonical digests after trimming algorithm prefixes
// and normalizing hex case. Either input may use an algorithm:hex form.
func compareDigests(container, expected, actual string) error {
	exp := normalizeDigest(expected)
	act := normalizeDigest(actual)
	if exp == "" || act == "" {
		return &opsError{
			message: fmt.Sprintf(
				"deploy verify: empty digest (container=%s expected=%q actual=%q)",
				container,
				expected,
				actual,
			),
		}
	}

	if exp != act {
		return &opsError{
			message: fmt.Sprintf(
				"deploy verify: digest mismatch on %s (expected=%s actual=%s)",
				container,
				expected,
				actual,
			),
		}
	}

	return nil
}

// normalizeDigest trims the optional algorithm prefix and lowercases hex for
// case-insensitive comparison with a bare digest.
func normalizeDigest(detail string) string {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return ""
	}

	if i := strings.LastIndex(detail, "@"); i >= 0 {
		detail = detail[i+1:]
	}

	_, after, ok := strings.Cut(detail, ":")
	if ok {
		return strings.ToLower(after)
	}

	return strings.ToLower(detail)
}
