{{- define "tack.selector" -}}
app.kubernetes.io/name: tack
app.kubernetes.io/instance: {{ .release | quote }}
app.kubernetes.io/component: {{ .component | quote }}
{{- end -}}

{{- define "tack.clusterFileInit" -}}
- name: foundationdb-cluster-file
  image: {{ .Values.images.server | quote }}
  command: ["/bin/cp", "/bootstrap/cluster-file", "/etc/foundationdb/fdb.cluster"]
  volumeMounts:
    - name: foundationdb-source
      mountPath: /bootstrap
      readOnly: true
    - name: foundationdb
      mountPath: /etc/foundationdb
{{- end -}}

{{- define "tack.commonVolumes" -}}
- name: foundationdb-source
{{- if .Values.foundationdb.secret }}
  secret:
    secretName: {{ .Values.foundationdb.secret | quote }}
    defaultMode: 0400
    items:
      - key: {{ .Values.foundationdb.key | quote }}
        path: cluster-file
{{- else }}
  configMap:
    name: {{ .Values.foundationdb.configMap | quote }}
    items:
      - key: {{ .Values.foundationdb.key | quote }}
        path: cluster-file
{{- end }}
- name: foundationdb
  emptyDir: {}
{{- with .Values.ledgerCa }}
{{- if .configMap }}
- name: ledger-ca
  configMap:
    name: {{ .configMap | quote }}
    items:
      - key: {{ default "ca.crt" .key | quote }}
        path: ca.crt
{{- end }}
{{- end }}
{{- end -}}

{{- define "tack.commonMounts" -}}
- name: credentials
  mountPath: /run/tack
  readOnly: true
- name: foundationdb
  mountPath: /etc/foundationdb
{{- with .Values.ledgerCa }}
{{- if .configMap }}
- name: ledger-ca
  mountPath: /etc/tack/ledger-certs
  readOnly: true
{{- end }}
{{- end }}
{{- end -}}

{{- define "tack.secretVolume" -}}
- name: credentials
  secret:
    secretName: {{ . | quote }}
    defaultMode: 0400
{{- end -}}
