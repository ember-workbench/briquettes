# Chart schema fixtures

The `*-kagent-558e3d761d8e.schema.json` fixtures are derived from
`helm/kagent-crds/templates/api.kagent.dev_<resource>.yaml` at
[kagent revision 558e3d761d8e](https://github.com/kagent-dev/kagent/tree/558e3d761d8e/helm/kagent-crds/templates). The chart targets kagent 1.1.0. Its EgressPolicy fixture uses the
[1.1.0 CRD](../../tests/integration/testdata/kagent-crds/api.kagent.dev_egresspolicies.yaml).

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
remain non-nullable. Existing references are a mutually exclusive entry form
for the composition resources. WorkerPool entries instead let `existingRef`
take precedence over their inherited managed defaults. The optional
WorkerPool reference namespace follows the [kagent 1.1.0 CRD](https://github.com/kagent-dev/kagent/blob/v1.1.0/helm/kagent-crds/templates/api.kagent.dev_harnesses.yaml)
and is exercised in the external-pool and explicit Harness substrate contracts.

`TestChartRenderedNativeSchemas` checks rendered resources against these pinned
contracts, including the direct-credential and configurable workload fixtures.
