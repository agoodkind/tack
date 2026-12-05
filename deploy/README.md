# Tack Kubernetes release

Tack publishes an attested `tack-kubernetes.tgz` archive to GHCR and shows
its immutable OCI reference in the release workflow summary. Each archive
includes the Helmfile, image references by digest, chart sources, and upstream
dependency lock.

Using the archive with Configs requires its OCI digest and a settings file
with the namespace, retained Proxmox StorageClass, resource allocations, and
Secret references. Helmfile reads the Tack image digests from `images.json`.
See the [render fixture](testdata/render.yaml) for settings and the
[workload chart](charts/tack/README.md) for required Secret keys.

Helmfile starts the operators and stores, then checks FoundationDB and Kafka
readiness before running the migration Jobs. It starts the application and
audit consumer after the migration Jobs succeed.
Configs manages the Cloudflare tunnel and its connectors through OpenTofu.
Helmfile uses the selected Kubernetes context for each command.

Optional SeaweedFS replication copies file chunks and metadata
to a separate filer. Enable `seaweedfsBackup.initialSnapshot` for the initial
copy, then disable it to resume from the source filer's checkpoint on
restart. Verify restoration and retention before replacing existing backups.
