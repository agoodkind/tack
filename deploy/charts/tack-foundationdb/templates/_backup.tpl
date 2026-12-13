{{- define "tack-foundationdb.backupEnvironment" -}}
- name: FDB_BLOB_CREDENTIALS
  value: /var/backup-credentials/credentials
{{- if .Values.backup.tls.secretName }}
- name: FDB_TLS_CERTIFICATE_FILE
  value: /var/fdb-certs/cert.pem
- name: FDB_TLS_KEY_FILE
  value: /var/fdb-certs/key.pem
- name: FDB_TLS_CA_FILE
  value: /var/fdb-certs/ca.pem
{{- end }}
{{- end }}

{{- define "tack-foundationdb.backupMounts" -}}
- name: backup-credentials
  mountPath: /var/backup-credentials
  readOnly: true
{{- if .Values.backup.tls.secretName }}
- name: fdb-certs
  mountPath: /var/fdb-certs
  readOnly: true
{{- end }}
{{- end }}

{{- define "tack-foundationdb.backupVolumes" -}}
- name: backup-credentials
  secret:
    secretName: {{ required "Set backup.credentials.secretName" .Values.backup.credentials.secretName | quote }}
    items:
      - key: {{ required "Set backup.credentials.key to the native FoundationDB credentials file key" .Values.backup.credentials.key | quote }}
        path: credentials
{{- with .Values.backup.tls }}
{{- if .secretName }}
- name: fdb-certs
  secret:
    secretName: {{ .secretName | quote }}
    items:
      - key: {{ required "Set backup.tls.certificateKey" .certificateKey | quote }}
        path: cert.pem
      - key: {{ required "Set backup.tls.privateKeyKey" .privateKeyKey | quote }}
        path: key.pem
      - key: {{ required "Set backup.tls.caKey" .caKey | quote }}
        path: ca.pem
{{- end }}
{{- end }}
{{- end }}
