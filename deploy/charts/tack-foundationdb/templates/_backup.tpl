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
    secretName: {{ .Values.backup.credentials.secretName | quote }}
    items:
      - key: {{ .Values.backup.credentials.key | quote }}
        path: credentials
{{- if .Values.backup.tls.secretName }}
- name: fdb-certs
  secret:
    secretName: {{ .Values.backup.tls.secretName | quote }}
    items:
      - key: {{ .Values.backup.tls.certificateKey | quote }}
        path: cert.pem
      - key: {{ .Values.backup.tls.privateKeyKey | quote }}
        path: key.pem
      - key: {{ .Values.backup.tls.caKey | quote }}
        path: ca.pem
{{- end }}
{{- end }}
