# Tack Kubernetes release

The Tack release workflow publishes an attested `tack-kubernetes.tgz` archive
to GHCR. The release evidence records the immutable OCI reference in
`deployment_bundle`. The archive includes the Helmfile, the exact image
references, the chart sources, and the upstream dependency lock.

Configs selects the OCI digest and supplies the namespace, retained Proxmox
StorageClass, resource allocations, and Secret references in a separate
settings file. The release reads its Tack image digests from `images.json`.
See the [render fixture](testdata/render.yaml) for settings and the
[workload chart](charts/tack/README.md) for required Secret keys.

The Helmfile starts the operators and stores before running Tack migrations.
The migration stage waits for the FoundationDB and Kafka resource status.
The application starts after Helm reports that the migration Jobs succeeded.
The tunnel starts after the application rollout. Helmfile uses the selected
Kubernetes context for each command.

Use the Configs release verification workflow to render the selected archive.
QA acceptance requires a fresh install, an upgrade with the same volumes,
and a worker replacement before the release can take production traffic.

The optional SeaweedFS replication workload copies file chunks and metadata
to a separate filer. Enable `seaweedfsBackup.initialSnapshot` for the initial
copy, then disable it to resume from the source filer's checkpoint on
restart. Verify restoration and retention before replacing existing backups.
