#!/usr/bin/env bash
# Copies pre-seeded DJL native libraries into OpenSearch's ml_cache data
# directory before starting OpenSearch so SingleStack IPv6 pods do not need
# outbound IPv4 access to publish.djl.ai.
set -euo pipefail

cache_src="/usr/share/opensearch/djl-cache"
cache_dst="/usr/share/opensearch/data/ml_cache"

if [[ -d "$cache_src" ]]; then
  mkdir -p "$cache_dst"
  for subdir in pytorch tokenizers; do
    if [[ -d "$cache_src/$subdir" ]]; then
      mkdir -p "$cache_dst/$subdir"
      cp -rn "$cache_src/$subdir/." "$cache_dst/$subdir/"
    fi
  done
fi

exec /usr/share/opensearch/opensearch-docker-entrypoint.upstream.sh "$@"
