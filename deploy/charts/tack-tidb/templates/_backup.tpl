{{- define "tack-tidb.backup-s3" -}}
provider: aws
endpoint: {{ required "set backup.endpoint to the SeaweedFS S3 endpoint" .storage.endpoint | quote }}
bucket: {{ required "set backup.bucket to the SeaweedFS bucket" .storage.bucket | quote }}
region: {{ required "set backup.region to the S3 region" .storage.region | quote }}
secretName: {{ required "set backup.secretName to the S3 credentials Secret" .storage.secretName | quote }}
forcePathStyle: true
prefix: {{ .prefix | quote }}
{{- end -}}

{{- define "tack-tidb.backup-br" -}}
toolImage: {{ printf "pingcap/br:%s" .Chart.AppVersion | quote }}
br:
  cluster: {{ .Release.Name | quote }}
  clusterNamespace: {{ .Release.Namespace | quote }}
{{- end -}}
