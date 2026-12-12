# Chart schema fixtures

The `*-kagent-558e3d761d8e.schema.json` fixtures are derived from
`helm/kagent-crds/templates/api.kagent.dev_<resource>.yaml` at
[kagent revision 558e3d761d8e](https://github.com/kagent-dev/kagent/tree/558e3d761d8e/helm/kagent-crds/templates),
the revision pinned by this repository's Go dependency. The chart targets kagent
1.0.1; changing the installation's CRDs requires checking this contract too.

Each file contains the served v1alpha3 `openAPIV3Schema`. Descriptions, defaults
and Kubernetes extensions are omitted. Objects with declared properties reject
unknown fields; arbitrary-map fields retain their native additionalProperties.
The POSIX `[:space:]` image-pattern class is expressed as JSON Schema `\s`.
Harness runtime exclusivity, BYO workload requirements and compaction structural
constraints are represented in JSON Schema. These fixtures do not evaluate CEL;
other semantic/admission checks remain with kagent.

The resource `spec` schemas are also embedded in `values.schema.json`. Harness
Substrate settings may be omitted there because the chart supplies defaults.
The Briquettes MCP registration may omit URL because `briquettesEndpoint` supplies it.
Optional native fields accept null in values so Helm overlays can remove them;
the templates strip null fields before rendering, and the rendered fixtures
remain non-nullable. Existing references are a mutually exclusive entry form.

`TestChartRenderedNativeSchemas` checks rendered resources against these pinned
contracts, including the direct-credential and configurable workload fixtures.
