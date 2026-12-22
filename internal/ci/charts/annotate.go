package charts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/go-github/v93/github"

	"goodkind.io/tack/internal/ci/image/release"
)

const (
	githubRepoEnvVar       = "GITHUB_REPOSITORY"
	githubSHAEnvVar        = "GITHUB_SHA"
	githubAuthEnvVar       = "GITHUB_TOKEN"
	releaseTagEnvVar       = "RELEASE_TAG"
	serverImageEnvVar      = "TACK_SERVER_IMAGE"
	auditConsumerEnvVar    = "TACK_AUDIT_CONSUMER_IMAGE"
	openSearchImageEnvVar  = "TACK_OPENSEARCH_IMAGE"
	chartReferencesEnvVar  = "HELM_CHART_REFERENCES"
	repositorySlugSegments = 2
)

var (
	errInvalidRepository = errors.New("GITHUB_REPOSITORY must use owner/repo format")
	errReleaseCommit     = errors.New("release targets a different commit than GITHUB_SHA")
)

type annotateInputs struct {
	owner           string
	repo            string
	commitSHA       string
	releaseTag      string
	token           string
	actor           string
	serverImage     string
	auditImage      string
	openSearchImage string
	chartReferences []ChartReference
}

// AnnotateRelease resolves immutable container image digests from GHCR and
// appends image and OCI Helm chart references to the GitHub release notes for
// RELEASE_TAG when those references are not yet recorded.
//
// Example environment inputs:
//
//	GITHUB_REPOSITORY=agoodkind/tack
//	RELEASE_TAG=v0.1.0
//	TACK_OPENSEARCH_IMAGE=ghcr.io/agoodkind/tack-opensearch
func AnnotateRelease(ctx context.Context) error {
	inputs, err := readAnnotateInputs()
	if err != nil {
		return err
	}

	ghClient, err := github.NewClient(
		github.WithAuthToken(inputs.token),
		github.WithTimeout(downloadTimeout),
	)
	if err != nil {
		slog.Error("charts.github_client_failed", slog.Any("error", err))

		return fmt.Errorf("create GitHub client: %w", err)
	}

	rel, _, err := ghClient.Repositories.GetReleaseByTag(
		ctx,
		inputs.owner,
		inputs.repo,
		inputs.releaseTag,
	)
	if err != nil {
		slog.Error(
			"charts.release_fetch_failed",
			slog.String("tag", inputs.releaseTag),
			slog.Any("error", err),
		)

		return fmt.Errorf("fetch release %s: %w", inputs.releaseTag, err)
	}

	if rel.GetTargetCommitish() != inputs.commitSHA {
		commitErr := fmt.Errorf(
			"%w: release %s targets %s, expected %s",
			errReleaseCommit,
			inputs.releaseTag,
			rel.GetTargetCommitish(),
			inputs.commitSHA,
		)
		slog.Error(
			"charts.release_commit_mismatch",
			slog.String("tag", inputs.releaseTag),
			slog.Any("error", commitErr),
		)

		return commitErr
	}

	refs, err := resolveReleaseImageRefs(ctx, inputs)
	if err != nil {
		return err
	}

	updatedBody, changed := FormatReleaseNotes(
		rel.GetBody(),
		inputs.commitSHA,
		refs.server,
		refs.audit,
		refs.openSearch,
		inputs.chartReferences,
	)

	if !changed {
		slog.Info("charts.release_already_annotated", slog.String("tag", inputs.releaseTag))

		return nil
	}

	_, _, err = ghClient.Repositories.UpdateRelease(
		ctx,
		inputs.owner,
		inputs.repo,
		rel.GetID(),
		github.UpdateReleaseRequest{Body: &updatedBody},
	)
	if err != nil {
		slog.Error(
			"charts.release_update_failed",
			slog.String("tag", inputs.releaseTag),
			slog.Any("error", err),
		)

		return fmt.Errorf("update release %s notes: %w", inputs.releaseTag, err)
	}

	slog.Info("charts.release_annotated", slog.String("tag", inputs.releaseTag))

	return nil
}

type releaseImageRefs struct {
	server     string
	audit      string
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

func readAnnotateInputs() (annotateInputs, error) {
	var inputs annotateInputs
	var repoSlug, rawCharts string

	for _, binding := range []struct {
		name string
		dest *string
	}{
		{githubRepoEnvVar, &repoSlug},
		{githubSHAEnvVar, &inputs.commitSHA},
		{releaseTagEnvVar, &inputs.releaseTag},
		{githubAuthEnvVar, &inputs.token},
		{actorEnvVar, &inputs.actor},
		{serverImageEnvVar, &inputs.serverImage},
		{auditConsumerEnvVar, &inputs.auditImage},
		{openSearchImageEnvVar, &inputs.openSearchImage},
		{chartReferencesEnvVar, &rawCharts},
	} {
		value, err := readRequiredEnv(binding.name)
		if err != nil {
			return annotateInputs{}, err
		}

		*binding.dest = value
	}

	parts := strings.Split(repoSlug, "/")
	if len(parts) != repositorySlugSegments || parts[0] == "" || parts[1] == "" {
		repoErr := fmt.Errorf("%w: %q", errInvalidRepository, repoSlug)
		slog.Error(
			"charts.repository_rejected",
			slog.String("repository", repoSlug),
			slog.Any("error", repoErr),
		)

		return annotateInputs{}, repoErr
	}

	if !release.IsCommitSHA(inputs.commitSHA) {
		shaErr := fmt.Errorf("%w: %q", errInvalidCommitSHA, inputs.commitSHA)
		slog.Error(
			"charts.sha_rejected",
			slog.String("sha", inputs.commitSHA),
			slog.Any("error", shaErr),
		)

		return annotateInputs{}, shaErr
	}

	chartRefs, err := ParseChartReferences(rawCharts)
	if err != nil {
		return annotateInputs{}, err
	}

	inputs.owner = parts[0]
	inputs.repo = parts[1]
	inputs.chartReferences = chartRefs

	return inputs, nil
}
