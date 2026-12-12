#!/usr/bin/env bash

# Resolve immutable multi-architecture container image digests for a Tack release.
#
# After the image workflow publishes tack-server and tack-audit-consumer tags
# for a commit on main, this script inspects both manifest lists in GHCR and
# writes their SHA-256 digests to GITHUB_OUTPUT for downstream workflow dispatch.
#
# Authenticate Docker for registry reads before running this script.
#
# Example:
# env GITHUB_SHA=419c72366974c022100a917d79b7eb6b06eb90fd \
#     GITHUB_OUTPUT=/tmp/github-output \
#     TACK_SERVER_IMAGE=ghcr.io/agoodkind/tack-server \
#     TACK_AUDIT_CONSUMER_IMAGE=ghcr.io/agoodkind/tack-audit-consumer \
#     bash scripts/resolve-release-digests.sh

set -euo pipefail

: "${GITHUB_SHA:?Set GITHUB_SHA to the released commit.}"
: "${GITHUB_OUTPUT:?Set GITHUB_OUTPUT to the GitHub Actions step output file.}"
: "${TACK_SERVER_IMAGE:?Set TACK_SERVER_IMAGE to the server image repository.}"
: "${TACK_AUDIT_CONSUMER_IMAGE:?Set TACK_AUDIT_CONSUMER_IMAGE to the audit consumer image repository.}"

fetch_image_digest() {
    local image_reference="$1"

    docker buildx imagetools inspect "$image_reference" --format '{{.Manifest.Digest}}'
}

resolve_image_digest() {
    local image_repository="$1"
    local image_digest

    if ! image_digest="$(fetch_image_digest "${image_repository}:${GITHUB_SHA}")"; then
        return 1
    fi
    if [[ ! "$image_digest" =~ ^sha256:[0-9a-f]{64}$ ]]; then
        printf 'Image %s did not return a SHA-256 digest.\n' "$image_repository" >&2
        return 1
    fi
    printf '%s\n' "$image_digest"
}

main() {
    local server_digest
    local consumer_digest

    if [[ ! "$GITHUB_SHA" =~ ^[0-9a-f]{40}$ ]]; then
        printf 'GITHUB_SHA must be a 40-character lowercase hexadecimal commit SHA.\n' >&2
        return 1
    fi

    server_digest="$(resolve_image_digest "$TACK_SERVER_IMAGE")"
    consumer_digest="$(resolve_image_digest "$TACK_AUDIT_CONSUMER_IMAGE")"

    printf 'server_digest=%s\n' "$server_digest" >> "$GITHUB_OUTPUT"
    printf 'consumer_digest=%s\n' "$consumer_digest" >> "$GITHUB_OUTPUT"
}

main
