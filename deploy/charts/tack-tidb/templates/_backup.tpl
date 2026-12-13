{{- define "tack-tidb.backup-s3" -}}
provider: aws
endpoint: {{ .storage.endpoint | quote }}
bucket: {{ .storage.bucket | quote }}
region: {{ .storage.region | quote }}
secretName: {{ .storage.secretName | quote }}
forcePathStyle: true
prefix: {{ .prefix | quote }}
{{- end -}}

{{- define "tack-tidb.backup-br" -}}
toolImage: {{ printf "pingcap/br:%s" .Chart.AppVersion | quote }}
br:
  cluster: {{ .Release.Name | quote }}
  clusterNamespace: {{ .Release.Namespace | quote }}
{{- end -}}
