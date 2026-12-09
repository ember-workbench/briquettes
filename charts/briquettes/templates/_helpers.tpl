{{- define "br.name" -}}{{ .Release.Name }}{{- end -}}
{{- define "br.kagentAPI" -}}api.kagent.dev/v1alpha3{{- end -}}
{{- define "br.expertRoles" -}}{{ list "spec" "implement" "review" "platform" | toYaml -}}{{- end -}}
{{- define "br.agentRoles" -}}{{ prepend (include "br.expertRoles" . | fromYamlArray) "foreman" | toYaml -}}{{- end -}}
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
{{- range $role := include "br.expertRoles" . | fromYamlArray }}
  {{ $role }}:
    namespace: {{ $.Release.Namespace | quote }}
    name: {{ printf "%s-%s" (include "br.name" $) $role | quote }}
{{- end }}
{{- end -}}
{{- define "br.substrate" -}}
workerPoolRef:
  name: {{ printf "%s-%s-pool" (include "br.name" .root) (get .root.Values.poolAssignments .group) | quote }}
snapshotPolicy:
  location: {{ .root.Values.snapshotLocation | quote }}
{{- end -}}
{{- define "br.githubForemanTools" -}}
{{- list "list_pull_requests" "pull_request_read" "update_pull_request" "actions_list" "actions_get" "get_job_logs" | toYaml -}}
{{- end -}}
{{- define "br.githubTools" -}}
{{- append (include "br.githubForemanTools" . | fromYamlArray) "create_pull_request" | toYaml -}}
{{- end -}}
{{- define "br.validate" -}}
{{- range $group, $pool := .Values.poolAssignments -}}
  {{- if not (hasKey $.Values.workerPools $pool) -}}
    {{- fail (printf "poolAssignments.%s refers to unknown pool %s" $group $pool) -}}
  {{- end -}}
{{- end -}}
{{- $poolNameMaxLength := 63 -}}
{{- $accounts := dict -}}
{{- if $.Values.briquettes.serviceAccount.create -}}
  {{- $_ := set $accounts (default (include "br.name" .) $.Values.briquettes.serviceAccount.name) true -}}
{{- end -}}
{{- range $key, $pool := .Values.workerPools -}}
  {{- $name := printf "%s-%s-pool" (include "br.name" $) $key -}}
  {{- if gt (len $name) $poolNameMaxLength -}}{{- fail "release and pool names must produce names of at most 63 characters" -}}{{- end -}}
  {{- range $field := list "labels" "annotations" -}}
    {{- range $name, $_ := (get $pool.template $field | default dict) -}}
      {{- if or (hasPrefix "ate.dev/" $name) (contains ".ate.dev/" $name) -}}
        {{- fail "worker pool template metadata reserves ate.dev keys for Substrate" -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
  {{- if $pool.serviceAccount.create -}}
    {{- $account := default $name $pool.template.serviceAccountName -}}
    {{- if hasKey $accounts $account -}}{{- fail (printf "duplicate managed ServiceAccount %s" $account) -}}{{- end -}}
    {{- $_ := set $accounts $account true -}}
  {{- end -}}
{{- end -}}
{{- range .Values.briquettes.env -}}
  {{- if has .name (list "KAGENT_URL" "BRIQUETTES_WEBHOOK_BASE_URL" "BRIQUETTES_LISTEN_ADDRESS" "TEMPORAL_ADDRESS" "TEMPORAL_NAMESPACE") -}}
    {{- fail (printf "briquettes.env cannot override chart-owned variable %s" .name) -}}
  {{- end -}}
{{- end -}}
{{- range .Values.briquettes.volumes -}}
  {{- if eq .name "config" -}}{{- fail "briquettes.volumes reserves config for Briquettes configuration" -}}{{- end -}}
{{- end -}}
{{- range .Values.briquettes.volumeMounts -}}
  {{- if or (eq .name "config") (eq .mountPath "/app/config") (hasPrefix "/app/config/" .mountPath) (hasPrefix (printf "%s/" (trimSuffix "/" .mountPath)) "/app/config/") -}}
    {{- fail "briquettes.volumeMounts cannot replace the Briquettes configuration mount" -}}
  {{- end -}}
{{- end -}}
{{- range $key, $model := .Values.models -}}
  {{- if not (hasKey $.Values.providers $model.provider) -}}
    {{- fail (printf "models.%s refers to unknown provider %s" $key $model.provider) -}}
  {{- end -}}
  {{- if hasKey $model "ollama" -}}
    {{- if not (get $.Values.providers $model.provider).actorJwt -}}
      {{- fail (printf "Ollama model %s requires a provider with actorJwt" $key) -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- range $role, $agent := .Values.agents -}}
  {{- if not (hasKey $.Values.models $agent.model) -}}
    {{- fail (printf "agents.%s refers to unknown model %s" $role $agent.model) -}}
  {{- end -}}
  {{- $usesOllama := hasKey (get $.Values.models $agent.model) "ollama" -}}
  {{- $usesADK := or (eq $role "foreman") (eq $role "platform") -}}
  {{- if and (eq $role "platform") (not $usesOllama) -}}
    {{- fail "agents.platform requires an Ollama model" -}}
  {{- end -}}
  {{- if not $usesADK -}}
    {{- $options := (get $.Values.models $agent.model).openAI | default dict -}}
    {{- if or $usesOllama (ne (default "responses" $options.apiFormat) "responses") (gt (len (omit $options "apiFormat")) 0) -}}
      {{- fail (printf "Codex agent %s requires Responses API and does not support additional OpenAI options" $role) -}}
    {{- end -}}
  {{- end -}}
  {{- if $usesADK -}}
    {{- $summary := $agent.compaction.model -}}
    {{- if and $summary (not (hasKey $.Values.models $summary)) -}}
      {{- fail (printf "%s compaction refers to unknown model %s" $role $summary) -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- end -}}
