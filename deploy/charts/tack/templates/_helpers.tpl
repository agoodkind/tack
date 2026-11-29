{{- define "tack.image" -}}
{{- if not (regexMatch "^[^[:space:]@]+@sha256:[a-f0-9]{64}$" .) -}}
{{- fail "Tack images must specify a repository and SHA-256 digest" -}}
{{- end -}}
{{- . | quote -}}
{{- end -}}

{{- define "tack.deploymentEnvironment" -}}
{{- $environment := required "environment is required" .Values.environment -}}
{{- if eq $environment "development" -}}
{{- fail "Kubernetes deployments require token-based authentication" -}}
{{- end -}}
{{- $environment -}}
{{- end -}}

{{- define "tack.sqlBackend" -}}
{{- $backend := .Values.sqlBackend -}}
{{- if not (has $backend (list "yugabyte" "tidb")) -}}
{{- fail "set sqlBackend to yugabyte or tidb" -}}
{{- end -}}
{{- $backend -}}
{{- end -}}

{{- define "tack.selector" -}}
app.kubernetes.io/name: tack
app.kubernetes.io/instance: {{ .release | quote }}
app.kubernetes.io/component: {{ .component | quote }}
{{- end -}}

{{- define "tack.environment" -}}
{{- range $name, $value := mergeOverwrite (deepCopy .shared) .workload .fixed }}
- name: {{ $name }}
  value: {{ $value | toString | quote }}
{{- end }}
{{- end -}}

{{- define "tack.clusterFileInit" -}}
- name: foundationdb-cluster-file
  image: {{ include "tack.image" .Values.images.server }}
  command: ["/bin/cp", "/bootstrap/cluster-file", "/etc/foundationdb/fdb.cluster"]
  volumeMounts:
    - name: foundationdb-source
      mountPath: /bootstrap
      readOnly: true
    - name: foundationdb
      mountPath: /etc/foundationdb
{{- end -}}

{{- define "tack.clusterFileVolumes" -}}
- name: foundationdb-source
  configMap:
    name: {{ required "foundationdb.configMap is required" .Values.foundationdb.configMap | quote }}
    items:
      - key: {{ .Values.foundationdb.key | quote }}
        path: cluster-file
- name: foundationdb
  emptyDir: {}
{{- end -}}

{{- define "tack.roleSecretMounts" -}}
- name: credentials
  mountPath: /run/tack
  readOnly: true
- name: foundationdb
  mountPath: /etc/foundationdb
{{- end -}}

{{- define "tack.secretVolume" -}}
- name: credentials
  secret:
    secretName: {{ required "a Secret name is required for each enabled Tack workload" . | quote }}
    defaultMode: 0400
{{- end -}}
