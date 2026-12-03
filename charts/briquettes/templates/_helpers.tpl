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
{{- define "br.config" -}}
foreman:
  namespace: {{ .Release.Namespace | quote }}
  name: {{ printf "%s-foreman" (include "br.name" .) | quote }}
repositories:
{{- range $key, $repo := .Values.repositories }}
  {{ $key }}:
    url: {{ $repo.url | quote }}
    sandbox:
      namespace: {{ $.Release.Namespace | quote }}
      template: {{ printf "%s-sandbox" (include "br.name" $) | quote }}
{{- end }}
experts:
{{- range $role := list "spec" "implement" "review" }}
  {{ $role }}:
    namespace: {{ $.Release.Namespace | quote }}
    name: {{ printf "%s-%s" (include "br.name" $) $role | quote }}
{{- end }}
{{- end -}}
{{- define "br.substrate" -}}
workerPoolRef:
  name: {{ include "br.name" . }}-pool
snapshotPolicy:
  location: {{ .Values.snapshotLocation | quote }}
{{- end -}}
{{- define "br.githubForemanTools" -}}
{{- list "list_pull_requests" "pull_request_read" "update_pull_request" "actions_list" "actions_get" "get_job_logs" | toYaml -}}
{{- end -}}
{{- define "br.githubTools" -}}
{{- append (include "br.githubForemanTools" . | fromYamlArray) "create_pull_request" | toYaml -}}
{{- end -}}
{{- define "br.validate" -}}
{{- range $key, $model := .Values.models -}}
  {{- if not (hasKey $.Values.providers $model.provider) -}}
    {{- fail (printf "models.%s refers to unknown provider %s" $key $model.provider) -}}
  {{- end -}}
{{- end -}}
{{- range $role, $agent := .Values.agents -}}
  {{- if not (hasKey $.Values.models $agent.model) -}}
    {{- fail (printf "agents.%s refers to unknown model %s" $role $agent.model) -}}
  {{- end -}}
  {{- if ne $role "foreman" -}}
    {{- $options := (get $.Values.models $agent.model).openAI | default dict -}}
    {{- if or (ne (default "responses" $options.apiFormat) "responses") (gt (len (omit $options "apiFormat")) 0) -}}
      {{- fail (printf "Codex agent %s requires Responses API and does not support additional OpenAI options" $role) -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- $summary := .Values.agents.foreman.compaction.model -}}
{{- if and $summary (not (hasKey .Values.models $summary)) -}}
  {{- fail (printf "foreman compaction refers to unknown model %s" $summary) -}}
{{- end -}}
{{- end -}}
