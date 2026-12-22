# kagent controller test fixtures

These six unmodified CRDs come from the [kagent CRD chart](https://github.com/kagent-dev/kagent/tree/v1.1.0/helm/kagent-crds/templates)
version 1.1.0, OCI digest
`sha256:d181713f787ef50a0f76a6edcb0f205c3c6ea50ee7e1ae6162f74bb572f0547a`.
See [LICENSE](LICENSE). Only controller integration tests install these files,
in an isolated envtest API server. Briquettes does not install production CRDs.

When upgrading the supported kagent release, run this from the repository
root with the intended version. Verify the printed digest, review the YAML
diff, update the version and digest here and run the integration suite.
Keep only the kinds the controller watches.

```sh
dir=$(mktemp -d)
helm pull oci://ghcr.io/kagent-dev/kagent/helm/kagent-crds --version 1.1.0 --untar --untardir "$dir"
for kind in agents harnesses agenttemplates modelconfigs egresspolicies sandboxtemplates; do
  cp "$dir/kagent-crds/templates/api.kagent.dev_${kind}.yaml" tests/integration/testdata/kagent-crds/
done
go test -race -count=1 -tags=integration ./tests/integration
```

The [chart schema fixtures](../../../../charts/testdata/README.md) serve a
different test boundary. They are reduced JSON schemas and omit Kubernetes
validation and defaulting needed by the API server.
