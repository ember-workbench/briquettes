{{- define "br.name" -}}{{ .Release.Name }}{{- end -}}
{{- define "br.kagentAPI" -}}api.kagent.dev/v1alpha3{{- end -}}
{{- define "br.selectorLabels" -}}
app.kubernetes.io/name: briquettes
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end -}}
{{- define "br.labels" -}}
{{ include "br.selectorLabels" . }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service | quote }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end -}}
{{- define "br.origin" -}}
{{- $url := urlParse . -}}
{{- printf "%s://%s" $url.scheme $url.host -}}
{{- end -}}
{{- define "br.validate" -}}
{{- if eq (include "br.imageTag" .) "latest" -}}
  {{- fail "briquettes.image.tag must use a release or commit tag for matching renderer images" -}}
{{- end -}}
{{- range .Values.briquettes.env -}}
  {{- if has .name (list "KAGENT_URL" "BRIQUETTES_NAMESPACE" "BRIQUETTES_WEBHOOK_BASE_URL" "BRIQUETTES_LISTEN_ADDRESS" "BRIQUETTES_MACHINE_LISTEN_ADDRESS" "BRIQUETTES_BROWSER_ORIGIN" "BRIQUETTES_GITHUB_ORGANIZATION" "BRIQUETTES_GITHUB_TEAM" "BRIQUETTES_GITHUB_CLIENT_ID" "BRIQUETTES_GITHUB_CLIENT_SECRET" "BRIQUETTES_SESSION_LIFETIME" "BRIQUETTES_SESSION_IDLE_TIMEOUT" "BRIQUETTES_ACTOR_ISSUER" "BRIQUETTES_ACTOR_AUDIENCE" "BRIQUETTES_CALLBACK_ISSUER" "BRIQUETTES_DATABASE_URL" "VENEER_URL" "VENEER_TOKEN") -}}
    {{- fail (printf "briquettes.env cannot override chart-owned variable %s" .name) -}}
  {{- end -}}
{{- end -}}
{{- end -}}

{{- define "br.imageTag" -}}
{{- .Values.briquettes.image.tag | default .Chart.AppVersion -}}
{{- end -}}

{{- define "br.veneerName" -}}
{{- $revision := printf "%s/%s:%s" .Release.Name .Values.briquettes.image.repository (include "br.imageTag" .) -}}
{{- printf "%s-veneer-%s" (.Release.Name | trunc 44 | trimSuffix "-" | trimSuffix ".") ($revision | sha256sum | trunc 10) -}}
{{- end -}}

{{- define "br.veneerSelector" -}}
app.kubernetes.io/name: briquettes-veneer
app.kubernetes.io/instance: {{ .Release.Name | quote }}
briquettes.dev/veneer-revision: {{ include "br.veneerName" . | quote }}
{{- end -}}

{{- define "br.veneerTokenName" -}}
{{- printf "%s-veneer-token" .Release.Name -}}
{{- end -}}

{{- define "br.veneerTokenEnv" -}}
- name: {{ index . 1 }}
  valueFrom:
    secretKeyRef:
      name: {{ include "br.veneerTokenName" (index . 0) | quote }}
      key: token
{{- end -}}

{{- define "br.briquettesContainer" -}}
image: {{ printf "%s:%s" .Values.briquettes.image.repository (include "br.imageTag" .) | quote }}
imagePullPolicy: {{ .Values.briquettes.image.pullPolicy }}
{{- with .Values.briquettes.securityContext }}
securityContext:
  {{- toYaml . | nindent 2 }}
{{- end }}
resources:
  {{- toYaml .Values.briquettes.resources | nindent 2 }}
{{- end -}}

{{- define "br.databaseEnv" -}}
- name: BRIQUETTES_DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ .Values.briquettes.databaseUrlSecret.name | quote }}
      key: {{ .Values.briquettes.databaseUrlSecret.key | quote }}
{{- end -}}
