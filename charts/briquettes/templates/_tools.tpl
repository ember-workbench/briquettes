{{/* Compose native bindings once for rendering and dependency collection. References
     in the dependency lists remain map keys, so aliases retain their own policies. */}}
{{- define "br.templateTools" -}}
{{- $entry := .entry -}}
{{- $bindings := concat ($entry.spec.tools | default list) ($entry.additionalTools | default list) -}}
{{- $order := list -}}
{{- $merged := dict -}}
{{- $servers := list -}}
{{- $children := list -}}
{{- $maxBindings := 50 -}}
{{- $maxMCPTools := 50 -}}
{{- $defaultAPIGroup := first (splitList "/" (include "br.kagentAPI" .root)) -}}
{{- range $input := $bindings -}}
  {{- $binding := deepCopy $input -}}
  {{- $_ := include "br.prune" $binding -}}
  {{- if eq (hasKey $binding "mcp") (hasKey $binding "subAgent") -}}
    {{- fail "tool bindings must select exactly one of mcp or subAgent" -}}
  {{- end -}}
  {{- if $binding.mcp -}}
    {{- $mcp := $binding.mcp -}}
    {{- $servers = append $servers $mcp.server.name -}}
    {{- $_ := set $mcp "server" (include "br.ref" (dict "root" $.root "map" "mcpServers" "ref" $mcp.server) | fromYaml) -}}
    {{- $identity := toJson (list (default $defaultAPIGroup $mcp.server.apiGroup) $mcp.server.kind (default $.root.Release.Namespace $mcp.server.namespace) $mcp.server.name) -}}
    {{- $id := printf "mcp:%s" $identity -}}
    {{- $explicit := hasKey $mcp "tools" -}}
    {{- if $explicit -}}
      {{- if empty $mcp.tools -}}{{- fail "an explicit MCP tools list must not be empty; omit tools for all-tools access" -}}{{- end -}}
      {{- $_ := set $mcp "tools" (uniq $mcp.tools) -}}
    {{- end -}}
    {{- if hasKey $merged $id -}}
      {{- $prior := (get $merged $id).mcp -}}
      {{- $options := omit $mcp "server" "tools" -}}
      {{- $previousOptions := omit $prior "server" "tools" -}}
      {{- $_ := set $options "requireApproval" (default false $mcp.requireApproval) -}}
      {{- $_ := set $previousOptions "requireApproval" (default false $prior.requireApproval) -}}
      {{- if not (deepEqual $options $previousOptions) -}}
        {{- fail (printf "conflicting MCP binding options for server %s" $mcp.server.name) -}}
      {{- end -}}
      {{- if ne $explicit (hasKey $prior "tools") -}}
        {{- fail (printf "cannot combine all-tools access and explicit tool lists for server %s" $mcp.server.name) -}}
      {{- end -}}
      {{- if $explicit -}}{{- $_ := set $prior "tools" (uniq (concat $prior.tools $mcp.tools)) -}}{{- end -}}
    {{- else -}}
      {{- $_ := set $merged $id $binding -}}
      {{- $order = append $order $id -}}
    {{- end -}}
    {{- $effective := (get $merged $id).mcp -}}
    {{- if and (hasKey $effective "tools") (gt (len $effective.tools) $maxMCPTools) -}}
      {{- fail (printf "combined MCP tools exceed the kagent limit of %d for server %s" $maxMCPTools $mcp.server.name) -}}
    {{- end -}}
  {{- else -}}
    {{- $child := $binding.subAgent -}}
    {{- $children = append $children $child.templateRef.name -}}
    {{- $_ := set $child "templateRef" (include "br.ref" (dict "root" $.root "map" "agentTemplates" "ref" $child.templateRef) | fromYaml) -}}
    {{- $id := printf "subAgent:%s" $child.name -}}
    {{- if hasKey $merged $id -}}
      {{- if not (deepEqual (get $merged $id) $binding) -}}{{- fail (printf "conflicting subagent binding %s" $child.name) -}}{{- end -}}
    {{- else -}}
      {{- $_ := set $merged $id $binding -}}
      {{- $order = append $order $id -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- if gt (len $order) $maxBindings -}}{{- fail (printf "combined tool bindings exceed the kagent limit of %d" $maxBindings) -}}{{- end -}}
{{- $tools := list -}}
{{- range $id := $order -}}{{- $tools = append $tools (get $merged $id) -}}{{- end -}}
{{- dict "tools" $tools "mcpServers" (uniq $servers) "subAgents" (uniq $children) | toJson -}}
{{- end -}}
