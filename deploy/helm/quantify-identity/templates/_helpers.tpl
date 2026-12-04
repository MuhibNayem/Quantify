{{- define "quantify-identity.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "quantify-identity.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "quantify-identity.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "quantify-identity.labels" -}}
helm.sh/chart: {{ include "quantify-identity.chart" . }}
{{ include "quantify-identity.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: quantify
{{- end }}

{{- define "quantify-identity.selectorLabels" -}}
app.kubernetes.io/name: {{ include "quantify-identity.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: identity
{{- end }}

{{- define "quantify-identity.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "quantify-identity.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "quantify-identity.image" -}}
{{- $tag := default .Chart.AppVersion .Values.image.tag -}}
{{- printf "%s:%s" .Values.image.repository $tag -}}
{{- end }}

{{- define "quantify-identity.secretName" -}}
{{- if .Values.externalSecrets.enabled -}}
{{- default (printf "%s-external" (include "quantify-identity.fullname" .)) .Values.externalSecrets.targetName -}}
{{- else -}}
{{- printf "%s-secret" (include "quantify-identity.fullname" .) -}}
{{- end -}}
{{- end }}

{{- define "quantify-identity.realmSecretName" -}}
{{- printf "%s-realm" (include "quantify-identity.fullname" .) -}}
{{- end }}

{{- define "quantify-identity.realmJson" -}}
{{- $realm := .Files.Get "files/realm-quantify.json" -}}
{{- $realm = replace "__SMTP_HOST__" .Values.smtp.host $realm -}}
{{- $realm = replace "__SMTP_PORT__" .Values.smtp.port $realm -}}
{{- $realm = replace "__SMTP_FROM__" .Values.smtp.from $realm -}}
{{- $realm = replace "__SMTP_REPLY_TO__" .Values.smtp.replyTo $realm -}}
{{- $realm = replace "__SMTP_USER__" .Values.secrets.smtpUser $realm -}}
{{- $realm = replace "__SMTP_PASSWORD__" .Values.secrets.smtpPassword $realm -}}
{{- $realm = replace "__SMTP_AUTH__" .Values.smtp.auth $realm -}}
{{- $realm = replace "__SMTP_STARTTLS__" .Values.smtp.starttls $realm -}}
{{- $realm = replace "__SMTP_SSL__" .Values.smtp.ssl $realm -}}
{{- $realm -}}
{{- end }}

{{- define "quantify-identity.dbUrl" -}}
{{- printf "jdbc:postgresql://%s:%s/%s" .Values.keycloak.db.host .Values.keycloak.db.port .Values.keycloak.db.name -}}
{{- end }}
