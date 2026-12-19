{{- define "tack-tidb.backup-s3" -}}
provider: aws
endpoint: {{ .storage.endpoint | quote }}
bucket: {{ .storage.bucket | quote }}
region: {{ .storage.region | quote }}
secretName: {{ .storage.secretName | quote }}
forcePathStyle: true
prefix: {{ .prefix | quote }}
{{- end -}}

{{- define "tack-tidb.backup-service-account" -}}
{{- if .Values.restore.name -}}
{{ printf "%s-backup-manager" .Release.Name }}
{{- else -}}
tidb-backup-manager
{{- end -}}
{{- end -}}

{{- define "tack-tidb.backup-br" -}}
serviceAccount: {{ include "tack-tidb.backup-service-account" . | quote }}
toolImage: {{ printf "pingcap/br:%s" .Chart.AppVersion | quote }}
br:
  cluster: {{ .Release.Name | quote }}
  clusterNamespace: {{ .Release.Namespace | quote }}
{{- end -}}
