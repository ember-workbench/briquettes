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
repositories:
{{- range $key, $repo := .Values.repositories }}
  {{ $key }}:
  {{- $team := required (printf "repositories.%s.team is required" $key) $repo.team }}
  {{- if not (hasKey $.Values.teams $team) }}
    {{- fail (printf "repositories.%s.team names unknown team %s" $key $team) }}
  {{- end }}
    team: {{ $team | quote }}
    url: {{ $repo.url | quote }}
    sandbox: {{ default (printf "%s-sandbox" (include "br.name" $)) $repo.sandbox | quote }}
{{- end }}
teams:
{{ toYaml .Values.teams | indent 2 }}
{{- end -}}
{{- define "br.workerPoolRef" -}}
{{- $key := get .root.Values.poolAssignments .group -}}
{{- if not (hasKey .root.Values.workerPools $key) -}}
  {{- fail (printf "poolAssignments.%s refers to unknown pool %s" .group $key) -}}
{{- end -}}
{{- $pool := get .root.Values.workerPools $key -}}
{{- if $pool.existingRef -}}
{{ toYaml $pool.existingRef }}
{{- else -}}
name: {{ printf "%s-%s-pool" (include "br.name" .root) $key | quote }}
{{- end -}}
{{- end -}}
{{- define "br.substrate" -}}
workerPoolRef:
  {{- include "br.workerPoolRef" . | nindent 2 }}
snapshotPolicy:
  location: {{ .root.Values.snapshotLocation | quote }}
{{- end -}}
{{- define "br.validate" -}}
{{- range $map := list "models" "harnesses" "mcpServers" "agentTemplates" "egressPolicies" -}}
  {{- range $key, $entry := get $.Values $map -}}
    {{- if and (eq $map "egressPolicies") (has $key (list "git" "sandbox-egress")) (not $entry.existingRef) -}}
      {{- fail (printf "egressPolicies.%s conflicts with a chart-owned policy name" $key) -}}
    {{- end -}}
    {{- if and (eq $map "agentTemplates") (eq $key "config") $entry.promptFile (not $entry.existingRef) (not (or $entry.spec.systemPrompt $entry.spec.systemPromptFrom)) -}}
      {{- fail "agentTemplates.config prompt ConfigMap conflicts with Briquettes configuration" -}}
    {{- end -}}
    {{- if and (eq $map "mcpServers") $entry.briquettesEndpoint (not $entry.existingRef) -}}
      {{- if or $entry.spec.url $entry.spec.actorJwt -}}{{- fail "briquettesEndpoint derives url and actorJwt; configure them under briquettes or disable briquettesEndpoint" -}}{{- end -}}
    {{- end -}}
    {{- if and (eq $map "harnesses") $entry.compactionPromptFile (not $entry.existingRef) -}}
      {{- if not (($entry.spec.kagent | default dict).compaction) -}}{{- fail "compactionPromptFile requires kagent.compaction" -}}{{- end -}}
    {{- end -}}
    {{- if ne $map "egressPolicies" -}}
      {{- $_ := include "br.collectPolicies" (dict "root" $ "map" $map "key" $key "seen" (dict) "policies" (dict)) -}}
    {{- end -}}
  {{- end -}}
{{- end -}}

{{- range $group, $_ := .Values.poolAssignments -}}
  {{- $_ := include "br.workerPoolRef" (dict "root" $ "group" $group) -}}
{{- end -}}
{{- $poolNameMaxLength := 63 -}}
{{- $accounts := dict -}}
{{- if $.Values.briquettes.serviceAccount.create -}}
  {{- $_ := set $accounts (default (include "br.name" .) $.Values.briquettes.serviceAccount.name) true -}}
{{- end -}}
{{- range $key, $pool := .Values.workerPools -}}
  {{- if $pool.existingRef -}}{{- continue -}}{{- end -}}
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
  {{- if has .name (list "KAGENT_URL" "BRIQUETTES_NAMESPACE" "BRIQUETTES_WEBHOOK_BASE_URL" "BRIQUETTES_LISTEN_ADDRESS" "BRIQUETTES_MACHINE_LISTEN_ADDRESS" "BRIQUETTES_BROWSER_ORIGIN" "BRIQUETTES_GITHUB_ORGANIZATION" "BRIQUETTES_GITHUB_TEAM" "BRIQUETTES_GITHUB_CLIENT_ID" "BRIQUETTES_GITHUB_CLIENT_SECRET" "BRIQUETTES_SESSION_LIFETIME" "BRIQUETTES_SESSION_IDLE_TIMEOUT" "BRIQUETTES_ACTOR_ISSUER" "BRIQUETTES_ACTOR_AUDIENCE" "BRIQUETTES_CALLBACK_ISSUER" "BRIQUETTES_DATABASE_URL") -}}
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
{{- range $key, $agent := .Values.agents -}}
  {{- $_ := include "br.ref" (dict "root" $ "map" "harnesses" "ref" $agent.harnessRef) -}}
  {{- $_ := include "br.ref" (dict "root" $ "map" "agentTemplates" "ref" $agent.template.ref) -}}
  {{- $_ := include "br.agentPolicies" (dict "root" $ "agent" $agent) -}}
  {{- $harness := get $.Values.harnesses $agent.harnessRef.name -}}
  {{- $template := get $.Values.agentTemplates $agent.template.ref.name -}}
  {{- if and (not $harness.existingRef) (not $template.existingRef) -}}
    {{- if and (not (kindIs "map" $harness.spec.byo)) (not $template.spec.modelConfig) -}}
      {{- fail (printf "agent %s requires a modelConfig for its managed harness" $key) -}}
    {{- end -}}
    {{- if and (kindIs "map" $harness.spec.codex) $template.spec.modelConfig -}}
      {{- $model := get $.Values.models $template.spec.modelConfig.name -}}
      {{- if and (not $model.existingRef) (eq (default "OpenAI" $model.spec.provider) "OpenAI") -}}
        {{- $options := deepCopy ($model.spec.openAI | default dict) -}}
        {{- $_ := include "br.prune" $options -}}
        {{- if or (ne (default "" $options.apiFormat) "responses") (gt (len (omit $options "apiFormat" "baseUrl")) 0) -}}
          {{- fail (printf "Codex agent %s requires Responses API and does not support additional OpenAI options" $key) -}}
        {{- end -}}
      {{- end -}}
      {{- if and (not $model.existingRef) (not (has (default "OpenAI" $model.spec.provider) (list "OpenAI" "Bedrock"))) -}}
        {{- fail (printf "Codex agent %s requires an OpenAI or Bedrock model" $key) -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- end -}}

{{/* Resource refs in values contain local keys; existingRef is the literal upstream ref. */}}
{{- define "br.ref" -}}
{{- if .ref.namespace -}}{{- fail "key references cannot set namespace; configure namespace in an existingRef entry" -}}{{- end -}}
{{- $entries := get .root.Values .map -}}
{{- $key := .ref.name -}}
{{- if or (not (hasKey $entries $key)) (not (get $entries $key)) -}}{{- fail (printf "unknown %s reference %s" .map $key) -}}{{- end -}}
{{- $entry := get $entries $key -}}
{{- if $entry.existingRef -}}
  {{- toYaml (mergeOverwrite (deepCopy .ref) $entry.existingRef) -}}
{{- else -}}
  {{- toYaml (mergeOverwrite (deepCopy .ref) (dict "name" (printf "%s-%s" (include "br.name" .root) $key))) -}}
{{- end -}}
{{- end -}}

{{- define "br.promptFile" -}}
{{- $prompt := .root.Files.Get (printf "files/agents/%s.md" .file) -}}
{{- if not $prompt -}}{{- fail (printf "unknown packaged prompt %s" .file) -}}{{- end -}}
{{- $prompt -}}
{{- end -}}

{{/* Collect chart-declared supplemental policies across the selected dependency tree.
     Kagent itself infers model/MCP endpoint access and native credential injection. */}}
{{- define "br.collectPolicies" -}}
{{- $id := printf "%s/%s" .map .key -}}
{{- if not (hasKey .seen $id) -}}
{{- $_ := set .seen $id true -}}
{{- $ref := include "br.ref" (dict "root" .root "map" .map "ref" (dict "name" .key)) -}}
{{- $entry := get (get .root.Values .map) .key -}}
{{- range $policy := $entry.egressPolicyRefs | default list -}}
  {{- $resolved := include "br.ref" (dict "root" $.root "map" "egressPolicies" "ref" $policy) | fromYaml -}}
  {{- $_ := set $.policies $resolved.name true -}}
{{- end -}}
{{- if not $entry.existingRef -}}
  {{- if eq .map "agentTemplates" -}}
    {{- with $entry.spec.modelConfig -}}
      {{- $_ := include "br.collectPolicies" (dict "root" $.root "map" "models" "key" .name "seen" $.seen "policies" $.policies) -}}
    {{- end -}}
    {{- $effective := include "br.templateTools" (dict "root" .root "entry" $entry) | fromJson -}}
    {{- range $server := $effective.mcpServers -}}
      {{- $_ := include "br.collectPolicies" (dict "root" $.root "map" "mcpServers" "key" $server "seen" $.seen "policies" $.policies) -}}
    {{- end -}}
    {{- range $child := $effective.subAgents -}}
      {{- $_ := include "br.collectPolicies" (dict "root" $.root "map" "agentTemplates" "key" $child "seen" $.seen "policies" $.policies) -}}
    {{- end -}}
  {{- else if eq .map "harnesses" -}}
    {{- with $entry.spec.kagent -}}
      {{- with .compaction -}}{{- with .summarizer -}}{{- with .modelConfigRef -}}
        {{- $_ := include "br.collectPolicies" (dict "root" $.root "map" "models" "key" .name "seen" $.seen "policies" $.policies) -}}
      {{- end -}}{{- end -}}{{- end -}}
      {{- with .memory -}}{{- with .modelConfigRef -}}
        {{- $_ := include "br.collectPolicies" (dict "root" $.root "map" "models" "key" .name "seen" $.seen "policies" $.policies) -}}
      {{- end -}}{{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "br.agentPolicies" -}}
{{- $policies := dict -}}
{{- range .root.Values.egressPolicyRefs.agents -}}{{- $_ := set $policies . true -}}{{- end -}}
{{- range .agent.egressPolicyRefs | default list -}}
  {{- $resolved := include "br.ref" (dict "root" $.root "map" "egressPolicies" "ref" .) | fromYaml -}}
  {{- $_ := set $policies $resolved.name true -}}
{{- end -}}
{{- $seen := dict -}}
{{- $_ := include "br.collectPolicies" (dict "root" .root "map" "harnesses" "key" .agent.harnessRef.name "seen" $seen "policies" $policies) -}}
{{- $_ := include "br.collectPolicies" (dict "root" .root "map" "agentTemplates" "key" .agent.template.ref.name "seen" $seen "policies" $policies) -}}
{{- $refs := list -}}
{{- range $name := keys $policies | sortAlpha -}}{{- $refs = append $refs (dict "name" $name) -}}{{- end -}}
{{- $maxEgressPolicyRefs := 16 -}}
{{- if gt (len $refs) $maxEgressPolicyRefs -}}{{- fail "combined agent egressPolicyRefs exceed the kagent limit of 16" -}}{{- end -}}
{{- toYaml $refs -}}
{{- end -}}

{{/* Drop null fields used to remove optional native settings in Helm overlays. */}}
{{- define "br.prune" -}}
{{- if kindIs "map" . -}}
  {{- range $key, $value := . -}}
    {{- if kindIs "invalid" $value -}}{{- $_ := unset $ $key -}}
    {{- else -}}{{- $_ := include "br.prune" $value -}}{{- end -}}
  {{- end -}}
{{- else if kindIs "slice" . -}}
  {{- range . -}}{{- $_ := include "br.prune" . -}}{{- end -}}
{{- end -}}
{{- end -}}


{{/* Native resource metadata, retaining chart-owned labels. */}}
{{- define "br.resourceMetadata" -}}
labels:
  {{- mergeOverwrite (deepCopy (.entry.labels | default dict)) (include "br.labels" .root | fromYaml) | toYaml | nindent 2 }}
{{- with .entry.annotations }}
annotations:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{- define "br.briquettesContainer" -}}
image: {{ printf "%s:%s" .Values.briquettes.image.repository (.Values.briquettes.image.tag | default .Chart.AppVersion) | quote }}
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
