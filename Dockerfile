ARG FDB_VERSION=7.4.8

# ── builder ───────────────────────────────────────────────────────────────────
FROM golang:1.27.5-bookworm AS builder
ARG FDB_VERSION

# Install FDB C client library (required by CGO bindings at link time)
RUN set -eux \
    && case "$(dpkg --print-architecture)" in \
         amd64) fdb_arch=amd64 ;; \
         arm64) fdb_arch=aarch64 ;; \
         *) echo "unsupported arch: $(dpkg --print-architecture)" >&2; exit 1 ;; \
       esac \
    && curl -fsSL \
    https://github.com/apple/foundationdb/releases/download/${FDB_VERSION}/foundationdb-clients_${FDB_VERSION}-1_${fdb_arch}.deb \
    -o /tmp/fdb-clients.deb \
    && dpkg -i /tmp/fdb-clients.deb \
    && rm /tmp/fdb-clients.deb

WORKDIR /src
COPY server/go.mod server/go.sum ./server/
COPY core/go.mod core/go.sum ./core/
COPY adapters/foundationdb/go.mod adapters/foundationdb/go.sum ./adapters/foundationdb/
COPY adapters/kafka/go.mod adapters/kafka/go.sum ./adapters/kafka/
COPY adapters/mcp/go.mod adapters/mcp/go.sum ./adapters/mcp/
COPY adapters/opensearch/go.mod adapters/opensearch/go.sum ./adapters/opensearch/
COPY adapters/tidb/go.mod adapters/tidb/go.sum ./adapters/tidb/
COPY testenv/go.mod testenv/go.sum ./testenv/
COPY audit-consumer/go.mod audit-consumer/go.sum ./audit-consumer/
COPY runtime/go.mod runtime/go.sum ./runtime/
COPY ops/go.mod ops/go.sum ./ops/
RUN go -C server mod download
COPY . .
WORKDIR /src/server

ARG COMMIT=unknown
ARG BUILD_TIME=unknown
ARG TAG=dev
ARG DIRTY=false
RUN CGO_ENABLED=1 go build -tags fdb -trimpath \
    -ldflags="-s -w \
        -X goodkind.io/tack/core/version.commit=${COMMIT} \
        -X goodkind.io/tack/core/version.buildTime=${BUILD_TIME} \
        -X goodkind.io/tack/core/version.tag=${TAG} \
        -X goodkind.io/tack/core/version.dirty=${DIRTY} \
        -X goodkind.io/gklog/version.Commit=${COMMIT} \
        -X goodkind.io/gklog/version.Dirty=${DIRTY} \
        -X goodkind.io/gklog/version.BuildTime=${BUILD_TIME}" \
    -o /bin/tack ./cmd/server

# ── runtime ───────────────────────────────────────────────────────────────────
FROM debian:bookworm-slim AS runtime
ARG FDB_VERSION

RUN set -eux \
    && apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
    && case "$(dpkg --print-architecture)" in \
         amd64) fdb_arch=amd64 ;; \
         arm64) fdb_arch=aarch64 ;; \
         *) echo "unsupported arch: $(dpkg --print-architecture)" >&2; exit 1 ;; \
       esac \
    && curl -fsSL \
       https://github.com/apple/foundationdb/releases/download/${FDB_VERSION}/foundationdb-clients_${FDB_VERSION}-1_${fdb_arch}.deb \
       -o /tmp/fdb-clients.deb \
    && dpkg -i /tmp/fdb-clients.deb \
    && rm /tmp/fdb-clients.deb \
    && apt-get remove -y curl && apt-get autoremove -y \
    && rm -rf /var/lib/apt/lists/*

# The /server symlink invokes tack for existing deploy and compose commands
# and for the image entrypoint.
COPY --from=builder /bin/tack /usr/local/bin/tack
RUN ln -s /usr/local/bin/tack /server
ENTRYPOINT ["/server"]
