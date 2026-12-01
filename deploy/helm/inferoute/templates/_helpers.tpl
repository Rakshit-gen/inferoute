{{- define "inferoute.name" -}}{{ .Release.Name }}-inferoute{{- end -}}
{{- define "inferoute.labels" -}}
app.kubernetes.io/name: inferoute
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
