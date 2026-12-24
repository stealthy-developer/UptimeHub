{{/* Chart name */}}
{{- define "uptimehub.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Fully qualified app name */}}
{{- define "uptimehub.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else if contains .Chart.Name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}

{{/* Common labels */}}
{{- define "uptimehub.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
app.kubernetes.io/name: {{ include "uptimehub.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: uptimehub
{{- end }}

{{/* Selector labels for one component: include "uptimehub.selectorLabels" (dict "ctx" . "component" "master") */}}
{{- define "uptimehub.selectorLabels" -}}
app.kubernetes.io/name: {{ include "uptimehub.name" .ctx }}
app.kubernetes.io/instance: {{ .ctx.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{/* Image reference: include "uptimehub.image" (dict "ctx" . "image" .Values.master.image) */}}
{{- define "uptimehub.image" -}}
{{- $tag := .image.tag | default .ctx.Values.imageTag | default .ctx.Chart.AppVersion -}}
{{- printf "%s:%s" .image.repository $tag -}}
{{- end }}

{{/* Resource names */}}
{{- define "uptimehub.master.fullname" -}}
{{- printf "%s-master" (include "uptimehub.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- define "uptimehub.frontend.fullname" -}}
{{- printf "%s-frontend" (include "uptimehub.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- define "uptimehub.postgresql.fullname" -}}
{{- printf "%s-postgresql" (include "uptimehub.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- define "uptimehub.agent.fullname" -}}
{{- printf "%s-agent" (include "uptimehub.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Secret holding JWT_SECRET / ADMIN_PASSWORD */}}
{{- define "uptimehub.master.secretName" -}}
{{- .Values.master.existingSecret | default (include "uptimehub.fullname" .) }}
{{- end }}

{{/* Address people open, for links in alerts; empty when unknown */}}
{{- define "uptimehub.publicUrl" -}}
{{- if .Values.master.publicUrl }}
{{- .Values.master.publicUrl }}
{{- else if .Values.ingress.enabled }}
{{- printf "%s://%s" (ternary "https" "http" (not (empty .Values.ingress.tls))) .Values.ingress.host }}
{{- end }}
{{- end }}

{{/*
METRICS_SERVICES for the master: "true" or "false" when metrics.perService
says so, "true" when Prometheus or Grafana is set up here, else empty (the
master then decides by METRICS_TOKEN)
*/}}
{{- define "uptimehub.metrics.perService" -}}
{{- /* Parentheses: upgrades with --reuse-values from 0.1 lack the newer keys */}}
{{- $m := .Values.metrics }}
{{- if kindIs "bool" $m.perService }}
{{- toString $m.perService }}
{{- else if $m.perService }}
{{- $m.perService }}
{{- else if or ($m.serviceMonitor).enabled ($m.prometheusRule).enabled ($m.grafanaDashboard).enabled }}
{{- "true" }}
{{- end }}
{{- end }}

{{/* "true" when the data is in a file; upgrades with --reuse-values from before 0.4 lack the key */}}
{{- define "uptimehub.sqlite" -}}
{{- if (.Values.sqlite).enabled }}true{{ end }}
{{- end }}

{{/* "true" when the master's file is copied to PostgreSQL before it starts */}}
{{- define "uptimehub.sqlite.copy" -}}
{{- if (.Values.sqlite).copyToPostgresql }}
{{- if include "uptimehub.sqlite" . }}
{{- fail "sqlite.copyToPostgresql needs sqlite.enabled=false: from then on, the data is in PostgreSQL" }}
{{- end }}true{{ end }}
{{- end }}

{{/* "true" when the pod needs the volume with the file */}}
{{- define "uptimehub.dataVolume" -}}
{{- if or (include "uptimehub.sqlite" .) (include "uptimehub.sqlite.copy" .) }}true{{ end }}
{{- end }}

{{/* Database connection */}}
{{- define "uptimehub.db.env" -}}
- name: DB_DRIVER
  value: postgres
- name: DB_HOST
  value: {{ include "uptimehub.db.host" . | quote }}
- name: DB_PORT
  value: {{ include "uptimehub.db.port" . | quote }}
- name: DB_NAME
  value: {{ include "uptimehub.db.name" . | quote }}
- name: DB_USER
  value: {{ include "uptimehub.db.user" . | quote }}
- name: DB_SSLMODE
  value: {{ include "uptimehub.db.sslMode" . | quote }}
- name: DB_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ include "uptimehub.db.secretName" . }}
      key: {{ include "uptimehub.db.secretKey" . }}
{{- end }}
{{- define "uptimehub.db.host" -}}
{{- if .Values.postgresql.enabled }}
{{- include "uptimehub.postgresql.fullname" . }}
{{- else }}
{{- required "Set externalDatabase.host, or enable the bundled postgresql" .Values.externalDatabase.host }}
{{- end }}
{{- end }}
{{- define "uptimehub.db.port" -}}
{{- if .Values.postgresql.enabled }}5432{{ else }}{{ .Values.externalDatabase.port }}{{ end }}
{{- end }}
{{- define "uptimehub.db.name" -}}
{{- if .Values.postgresql.enabled }}{{ .Values.postgresql.database }}{{ else }}{{ .Values.externalDatabase.database }}{{ end }}
{{- end }}
{{- define "uptimehub.db.user" -}}
{{- if .Values.postgresql.enabled }}{{ .Values.postgresql.username }}{{ else }}{{ .Values.externalDatabase.username }}{{ end }}
{{- end }}
{{- define "uptimehub.db.sslMode" -}}
{{- if .Values.postgresql.enabled }}disable{{ else }}{{ .Values.externalDatabase.sslMode }}{{ end }}
{{- end }}
{{- define "uptimehub.db.secretName" -}}
{{- if and .Values.postgresql.enabled .Values.postgresql.existingSecret }}
{{- .Values.postgresql.existingSecret }}
{{- else if and (not .Values.postgresql.enabled) .Values.externalDatabase.existingSecret }}
{{- .Values.externalDatabase.existingSecret }}
{{- else }}
{{- include "uptimehub.fullname" . }}
{{- end }}
{{- end }}
{{- define "uptimehub.db.secretKey" -}}
{{- if and .Values.postgresql.enabled .Values.postgresql.existingSecret }}POSTGRES_PASSWORD{{ else }}DB_PASSWORD{{ end }}
{{- end }}
{{/* True when the chart's own Secret must carry DB_PASSWORD */}}
{{- define "uptimehub.db.ownSecret" -}}
{{- if include "uptimehub.sqlite" . }}{{ else if .Values.postgresql.enabled }}{{ if not .Values.postgresql.existingSecret }}true{{ end }}{{ else }}{{ if not .Values.externalDatabase.existingSecret }}true{{ end }}{{ end }}
{{- end }}

{{/*
Reuse a value already stored in the chart's Secret so generated passwords
survive upgrades: include "uptimehub.secretValue" (dict "ctx" . "key" "JWT_SECRET" "value" .Values.master.jwtSecret "length" 48)
*/}}
{{- define "uptimehub.secretValue" -}}
{{- if .value }}
{{- .value }}
{{- else }}
{{- $existing := lookup "v1" "Secret" .ctx.Release.Namespace (include "uptimehub.fullname" .ctx) }}
{{- if and $existing (index $existing.data .key) }}
{{- index $existing.data .key | b64dec }}
{{- else }}
{{- randAlphaNum (int .length) }}
{{- end }}
{{- end }}
{{- end }}

{{/* In-cluster master URL used by the bundled agent */}}
{{- define "uptimehub.agent.masterUrl" -}}
{{- .Values.agent.masterUrl | default (printf "http://%s:%d" (include "uptimehub.master.fullname" .) (int .Values.master.service.port)) }}
{{- end }}

{{- define "uptimehub.agent.serviceAccountName" -}}
{{- if .Values.agent.serviceAccount.create }}
{{- .Values.agent.serviceAccount.name | default (include "uptimehub.agent.fullname" .) }}
{{- else }}
{{- .Values.agent.serviceAccount.name | default "default" }}
{{- end }}
{{- end }}

{{- define "uptimehub.agent.secretName" -}}
{{- .Values.agent.existingSecret | default (include "uptimehub.agent.fullname" .) }}
{{- end }}
