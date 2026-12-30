package charts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

type resource struct {
	Rules      []struct{ Resources, Verbs []string } `yaml:"rules"`
	APIVersion string                                `yaml:"apiVersion"`
	Kind       string                                `yaml:"kind"`
	Metadata   struct {
		Name        string            `yaml:"name"`
		Namespace   string            `yaml:"namespace"`
		Labels      map[string]string `yaml:"labels"`
		Annotations map[string]string `yaml:"annotations"`
	} `yaml:"metadata"`
	Spec map[string]any    `yaml:"spec"`
	Data map[string]string `yaml:"data"`
}

func helm(t *testing.T, args ...string) []byte {
	t.Helper()
	binary := helmBinary
	cmd := exec.CommandContext(t.Context(), binary, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, "%s", stderr.String())
	return out
}

func render(t *testing.T, release, namespace string, extra ...string) []resource {
	t.Helper()
	args := []string{"template", release, "briquettes", "--namespace", namespace, "-f", "testdata/direct.yaml"}
	args = append(args, extra...)
	return decodeResources(t, helm(t, args...))
}

func decodeResources(t *testing.T, output []byte) []resource {
	t.Helper()
	decoder := yaml.NewDecoder(bytes.NewReader(output))
	var resources []resource
	for {
		var r resource
		err := decoder.Decode(&r)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		if r.Kind != "" {
			resources = append(resources, r)
		}
	}
	return resources
}

func find(t *testing.T, resources []resource, kind, name string) resource {
	t.Helper()
	for _, r := range resources {
		if r.Kind == kind && r.Metadata.Name == name {
			return r
		}
	}
	t.Fatalf("missing %s %s", kind, name)
	return resource{}
}

func TestChartBriquettesResources(t *testing.T) {
	resources := render(t, "trial", "team")
	server := find(t, resources, "RemoteMCPServer", "briquettes")
	require.Equal(t, "team", server.Metadata.Namespace)
	require.Equal(t, "api.kagent.dev/v1alpha3", server.APIVersion)
	require.Equal(t, "https://briquettes.example.com/mcp", server.Spec["url"])
	require.Equal(t, "STREAMABLE_HTTP", server.Spec["protocol"])
	require.Equal(t, map[string]any{"audiences": []any{"briquettes", "kagent-agent-info"}}, server.Spec["actorJwt"])
	kagentResources := 0
	for _, r := range resources {
		if strings.HasPrefix(r.APIVersion, "api.kagent.dev/") {
			kagentResources++
			require.Equal(t, "RemoteMCPServer", r.Kind)
			require.Equal(t, "briquettes", r.Metadata.Name)
		}
		require.NotEqual(t, "WorkerPool", r.Kind)
		require.NotEqual(t, "CustomResourceDefinition", r.Kind)
		require.NotEqual(t, "ConfigMap", r.Kind)
	}
	require.Equal(t, 1, kagentResources)
	find(t, resources, "Deployment", "trial")
	find(t, resources, "Deployment", "trial-controller")
}

func TestChartBriquettesMCPEndpoint(t *testing.T) {
	resources := render(t, "trial", "team", "--set-string", "briquettes.origin=https://alternate.example.com", "--set-string", "briquettes.actorJwt.audiences[0]=alternate,briquettes.actorJwt.audiences[1]=kagent-agent-info,briquettes.actorJwt.audiences[2]=audit")
	server := find(t, resources, "RemoteMCPServer", "briquettes")
	require.Equal(t, "https://alternate.example.com/mcp", server.Spec["url"])
	require.Equal(t, map[string]any{"audiences": []any{"alternate", "kagent-agent-info", "audit"}}, server.Spec["actorJwt"])
	pod := find(t, resources, "Deployment", "trial").Spec["template"].(map[string]any)["spec"].(map[string]any)
	require.Contains(t, pod["containers"].([]any)[0].(map[string]any)["env"], map[string]any{"name": "BRIQUETTES_ACTOR_AUDIENCE", "value": "alternate"})
}

func TestChartStartsWithoutSandboxTemplateConfiguration(t *testing.T) {
	resources := render(t, "trial", "team")
	pod := find(t, resources, "Deployment", "trial").Spec["template"].(map[string]any)["spec"].(map[string]any)
	require.Len(t, pod["volumes"], 1)
	require.Len(t, pod["containers"].([]any)[0].(map[string]any)["volumeMounts"], 1)
}

func TestChartRejectsInvalidConfiguration(t *testing.T) {
	binary := helmBinary
	for _, row := range []struct{ flag, want string }{
		{"briquettes.databaseUrlSecret.name=", "/briquettes/databaseUrlSecret/name"},
		{"briquettes.databaseUrlSecret.key=", "/briquettes/databaseUrlSecret/key"},
		{"briquettes.databaseUrlSecret.key=invalid/key", "/briquettes/databaseUrlSecret/key"},
		{"briquettes.origin=", "/briquettes/origin"},
		{"briquettes.origin=http://briquettes.example.com", "/briquettes/origin"},
		{"briquettes.authentication.browserOrigin=", "/briquettes/authentication/browserOrigin"},
		{"briquettes.authentication.githubOrganization=", "/briquettes/authentication/githubOrganization"},
		{"briquettes.authentication.githubTeam=", "/briquettes/authentication/githubTeam"},
		{"briquettes.authentication.githubClientID=", "/briquettes/authentication/githubClientID"},
		{"briquettes.authentication.credentialsSecret=", "/briquettes/authentication/credentialsSecret"},
		{"briquettes.authentication.sessionLifetime=", "/briquettes/authentication/sessionLifetime"},
		{"briquettes.authentication.sessionIdleTimeout=", "/briquettes/authentication/sessionIdleTimeout"},
		{"briquettes.authentication.actorIssuer=", "/briquettes/authentication/actorIssuer"},
		{"briquettes.authentication.callbackIssuer=", "/briquettes/authentication/callbackIssuer"},
		{"briquettes.authentication.browserOrigin=https://BRIQUETTES.EXAMPLE.COM:443", "must be distinct HTTPS origins"},
		{"briquettes.env[0].name=BRIQUETTES_DATABASE_URL,briquettes.env[0].value=other", "chart-owned variable"},
		{"briquettes.image.tag=latest", "use a release or commit tag"},
		{"briquettes.securityContext.unknown=true", "unknown"},
		{"briquettes.strategy.type=Recreate", "rollingUpdate"},
		{"service.nodePort=30080", "nodePort"},
		{"replicaCount=2", "replicaCount"},
		{"sandboxTemplate=development", "sandboxTemplate"},
		{"agents.foreman.harnessRef.name=foreman", "agents"},
		{"workerPools.agents.replicas=1", "workerPools"},
		{"skills.image=ghcr.io/example/skills:latest", "skills"},
		{"mcpServers.briquettes.spec.url=https://example.com", "mcpServers"},
	} {
		t.Run(row.flag, func(t *testing.T) {
			out, err := exec.CommandContext(t.Context(), binary, "template", "trial", "briquettes", "-f", "testdata/direct.yaml", "--set", row.flag).CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(out), row.want)
		})
	}
}

func TestPackagedChartRelease(t *testing.T) {
	dir := t.TempDir()
	helm(t, "package", "briquettes", "--destination", dir, "--version", "0.999.0", "--app-version", "0.999.0")
	archive := filepath.Join(dir, "briquettes-0.999.0.tgz")
	f, err := os.Open(archive)
	require.NoError(t, err)
	defer f.Close()
	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		body, err := io.ReadAll(tr)
		require.NoError(t, err)
		files[h.Name] = body
	}
	for name := range files {
		require.False(t, strings.HasPrefix(name, "briquettes/files/"), "unexpected bundled agent content: %s", name)
	}
	var metadata map[string]any
	require.NoError(t, yaml.Unmarshal(files["briquettes/Chart.yaml"], &metadata))
	require.Equal(t, "0.999.0", metadata["version"])
	require.Equal(t, "0.999.0", metadata["appVersion"])
	output := helm(t, "template", "trial", archive, "-f", "testdata/direct.yaml")
	require.Contains(t, string(output), "ghcr.io/ember-workbench/briquettes:0.999.0")
	resources := decodeResources(t, output)
	find(t, resources, "RemoteMCPServer", "briquettes")
	find(t, resources, "Deployment", "trial")

	// Helm stores base64(gzip(JSON release)) in a Kubernetes Secret. Check that
	// representation, rather than the compressed chart archive alone.
	release := helm(t, "install", "trial", archive,
		"--dry-run=client", "--disable-openapi-validation", "--kubeconfig", os.DevNull,
		"--output", "json", "-f", "testdata/direct.yaml")
	var compact, compressed bytes.Buffer
	require.NoError(t, json.Compact(&compact, release))
	writer, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	require.NoError(t, err)
	_, err = writer.Write(compact.Bytes())
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	encodedSize := base64.StdEncoding.EncodedLen(compressed.Len())
	require.LessOrEqual(t, encodedSize, 1048576, "Helm release must fit the Kubernetes Secret data limit")
	t.Logf("Helm release record: %d bytes", encodedSize)

}

func TestChartPreservesStringScalars(t *testing.T) {
	// Untyped decoding exposes implicit booleans instead of coercing them into Go string fields.
	output := helm(t, "template", "true", "briquettes", "--namespace", "false", "-f", "testdata/direct.yaml")
	decoder := yaml.NewDecoder(strings.NewReader(string(output)))
	for {
		var r map[string]any
		err := decoder.Decode(&r)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		metadata := r["metadata"].(map[string]any)
		require.IsType(t, "", metadata["name"], "metadata.name must stay a string")
		require.Equal(t, "false", metadata["namespace"])
		if r["kind"] == "Service" {
			selector := r["spec"].(map[string]any)["selector"].(map[string]any)
			require.Equal(t, "true", selector["app.kubernetes.io/instance"])
		}
	}
}

func TestChartZeroReplicas(t *testing.T) {
	resources := render(t, "briquettes", "briquettes", "--set", "briquettes.replicas=0", "--set", "briquettes.catalogueReplicas=0")
	require.Equal(t, 0, find(t, resources, "Deployment", "briquettes").Spec["replicas"])
	require.Equal(t, 0, find(t, resources, "Deployment", "briquettes-controller").Spec["replicas"])
}

func TestChartLabelsAndStableSelectors(t *testing.T) {
	resources := render(t, "briquettes", "briquettes")
	for _, r := range resources {
		require.Equal(t, "briquettes", r.Metadata.Labels["app.kubernetes.io/name"], "%s/%s", r.Kind, r.Metadata.Name)
		require.Equal(t, "briquettes", r.Metadata.Labels["app.kubernetes.io/instance"])
		require.Equal(t, "Helm", r.Metadata.Labels["app.kubernetes.io/managed-by"])
		require.Equal(t, "briquettes-0.0.0-dev", r.Metadata.Labels["helm.sh/chart"])
		require.Equal(t, "0.0.0-dev", r.Metadata.Labels["app.kubernetes.io/version"])
	}
	selector := map[string]any{"app.kubernetes.io/name": "briquettes", "app.kubernetes.io/instance": "briquettes"}
	deployment := find(t, resources, "Deployment", "briquettes")
	require.Equal(t, selector, deployment.Spec["selector"].(map[string]any)["matchLabels"])
	require.Equal(t, selector, find(t, resources, "Service", "briquettes").Spec["selector"])
	podLabels := deployment.Spec["template"].(map[string]any)["metadata"].(map[string]any)["labels"].(map[string]any)
	for key, value := range selector {
		require.Equal(t, value, podLabels[key])
	}
	require.Equal(t, "Helm", podLabels["app.kubernetes.io/managed-by"])
}

func TestChartWorkloadConfiguration(t *testing.T) {
	resources := render(t, "trial", "other", "-f", "testdata/configurable.yaml", "--set", "briquettes.databaseUrlSecret.key=connection-string")
	deployment := find(t, resources, "Deployment", "trial")
	require.Equal(t, "operations", deployment.Metadata.Annotations["example.com/owner"])
	require.Equal(t, 2, deployment.Spec["replicas"])
	require.Equal(t, map[string]any{"type": "Recreate"}, deployment.Spec["strategy"])
	pod := deployment.Spec["template"].(map[string]any)
	labels := pod["metadata"].(map[string]any)["labels"].(map[string]any)
	require.Equal(t, "platform", labels["team"])
	require.Equal(t, "trial", labels["app.kubernetes.io/instance"])
	annotations := pod["metadata"].(map[string]any)["annotations"].(map[string]any)
	require.Equal(t, "true", annotations["example.com/scrape"])
	require.NotContains(t, annotations, "checksum/config")
	spec := pod["spec"].(map[string]any)
	require.Equal(t, "trial", spec["serviceAccountName"])
	require.Equal(t, true, spec["automountServiceAccountToken"])
	require.Equal(t, 45, spec["terminationGracePeriodSeconds"])
	require.Equal(t, map[string]any{"pool": "services", "kubernetes.io/arch": "amd64"}, spec["nodeSelector"])
	require.Contains(t, spec, "affinity")
	require.Len(t, spec["topologySpreadConstraints"], 1)
	require.Equal(t, 1000, spec["securityContext"].(map[string]any)["fsGroup"])
	container := spec["containers"].([]any)[0].(map[string]any)
	require.Equal(t, "Always", container["imagePullPolicy"])
	require.NotContains(t, container, "startupProbe")
	require.Equal(t, 7, container["readinessProbe"].(map[string]any)["periodSeconds"])
	require.Equal(t, 30, container["livenessProbe"].(map[string]any)["periodSeconds"])
	require.Equal(t, 1000, container["securityContext"].(map[string]any)["runAsUser"])
	databaseEnv := map[string]any{
		"name":      "BRIQUETTES_DATABASE_URL",
		"valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": "briquettes-cnpg-app", "key": "connection-string"}},
	}
	require.Contains(t, container["env"], databaseEnv)
	initContainers := spec["initContainers"].([]any)
	require.Len(t, initContainers, 1)
	migrate := initContainers[0].(map[string]any)
	require.Equal(t, "migrate", migrate["name"])
	require.Equal(t, []any{"migrate"}, migrate["args"])
	require.Equal(t, []any{databaseEnv}, migrate["env"])
	require.NotContains(t, migrate, "envFrom")
	for _, field := range []string{"image", "imagePullPolicy", "securityContext", "resources"} {
		require.Equal(t, container[field], migrate[field], field)
	}
	require.Contains(t, container["env"], map[string]any{"name": "EXAMPLE_SETTING", "value": "enabled"})
	require.Len(t, container["envFrom"], 1)
	require.Len(t, spec["volumes"], 2)
	require.Len(t, container["volumeMounts"], 2)
	require.Contains(t, container["volumeMounts"], map[string]any{"name": "github-installation", "mountPath": "/app/github", "readOnly": true})
	require.Contains(t, spec["volumes"], map[string]any{"name": "github-installation", "secret": map[string]any{"secretName": "github-credentials", "items": []any{map[string]any{"key": "token", "path": "token"}}}})
	require.Equal(t, "1Gi", container["resources"].(map[string]any)["limits"].(map[string]any)["memory"])
	service := find(t, resources, "Service", "trial")
	require.Equal(t, "NodePort", service.Spec["type"])
	require.Equal(t, "public", service.Metadata.Annotations["example.com/service"])
	require.Equal(t, "trial", service.Metadata.Labels["app.kubernetes.io/instance"])
	port := service.Spec["ports"].([]any)[0].(map[string]any)
	require.Equal(t, 8080, port["port"])
	require.Equal(t, 30080, port["nodePort"])
	require.Equal(t, "public", find(t, resources, "Ingress", "trial").Metadata.Annotations["example.com/ingress"])
}

func TestChartVeneerRendererIsIndependent(t *testing.T) {
	serviceName := func(resources []resource) string {
		for _, item := range resources {
			if item.Kind == "Service" && strings.HasPrefix(item.Metadata.Name, "trial-veneer-") {
				return item.Metadata.Name
			}
		}
		t.Fatal("missing private renderer Service")
		return ""
	}

	resources := render(t, "trial", "team", "--set", "service.port=4300,briquettes.image.tag=0.2.0")
	name := serviceName(resources)
	require.NotEqual(t, name, serviceName(render(t, "trial", "team", "--set", "briquettes.image.tag=0.2.1")))
	goPod := find(t, resources, "Deployment", "trial").Spec["template"].(map[string]any)["spec"].(map[string]any)
	require.Len(t, goPod["initContainers"], 1)
	goContainer := goPod["containers"].([]any)[0].(map[string]any)
	require.Contains(t, goContainer["env"], map[string]any{"name": "VENEER_URL", "value": "http://" + name + ":4300"})

	renderer := find(t, resources, "Deployment", name)
	renderPod := renderer.Spec["template"].(map[string]any)["spec"].(map[string]any)
	rendererContainer := renderPod["containers"].([]any)[0].(map[string]any)
	require.Equal(t, goContainer["image"].(string)+"-veneer", rendererContainer["image"])
	require.Contains(t, rendererContainer, "readinessProbe")
	token := find(t, resources, "Secret", "trial-veneer-token")
	for _, container := range []struct {
		name string
		spec map[string]any
	}{{"VENEER_TOKEN", goContainer}, {"VENEER_SIDECAR_TOKEN", rendererContainer}} {
		require.Contains(t, container.spec["env"], map[string]any{
			"name": container.name, "valueFrom": map[string]any{
				"secretKeyRef": map[string]any{"name": token.Metadata.Name, "key": "token"},
			},
		})
	}
	renderService := find(t, resources, "Service", name)
	require.Equal(t, "ClusterIP", renderService.Spec["type"])
	require.Equal(t, renderer.Spec["selector"].(map[string]any)["matchLabels"], renderService.Spec["selector"])
	require.NotEqual(t, find(t, resources, "Service", "trial").Spec["selector"], renderService.Spec["selector"])
}

func TestChartVeneerNamesUseTheFullReleaseName(t *testing.T) {
	prefix := strings.Repeat("a", 52)
	resourcesA := render(t, prefix+"a", "team", "--show-only", "templates/veneer.yaml")
	resourcesB := render(t, prefix+"b", "team", "--show-only", "templates/veneer.yaml")
	for _, kind := range []string{"Deployment", "Service", "Secret"} {
		names := make(map[string]struct{})
		for _, item := range append(resourcesA, resourcesB...) {
			if item.Kind == kind {
				names[item.Metadata.Name] = struct{}{}
			}
		}
		require.Len(t, names, 2, "%s names must differ between Helm releases", kind)
	}
}

func TestChartRenderedNativeSchemas(t *testing.T) {
	for _, row := range []struct{ kind, file string }{
		{"Deployment", "deployment-v1.35.0.schema.json"},
		{"RemoteMCPServer", "remotemcpservers-kagent-558e3d761d8e.schema.json"},
	} {
		t.Run(row.kind, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", row.file))
			require.NoError(t, err)
			var document any
			require.NoError(t, json.Unmarshal(body, &document))
			compiler := jsonschema.NewCompiler()
			require.NoError(t, compiler.AddResource("schema.json", document))
			schema, err := compiler.Compile("schema.json")
			require.NoError(t, err)
			for _, flags := range [][]string{nil, {"-f", "testdata/configurable.yaml"}, {"-f", fluxExampleValues(t)}} {
				output := helm(t, append([]string{"template", "trial", "briquettes", "-f", "testdata/direct.yaml"}, flags...)...)
				decoder := yaml.NewDecoder(bytes.NewReader(output))
				for {
					var resource map[string]any
					err := decoder.Decode(&resource)
					if err == io.EOF {
						break
					}
					require.NoError(t, err)
					if resource["kind"] != row.kind {
						continue
					}
					body, err := json.Marshal(resource)
					require.NoError(t, err)
					var value any
					require.NoError(t, json.Unmarshal(body, &value))
					require.NoError(t, schema.Validate(value), "%v", resource["metadata"])
				}
			}
		})
	}
}

func TestCatalogueController(t *testing.T) {
	resources := render(t, "trial", "team")
	deployment := find(t, resources, "Deployment", "trial-controller")
	require.Equal(t, 1, deployment.Spec["replicas"])
	template := deployment.Spec["template"].(map[string]any)
	labels := template["metadata"].(map[string]any)["labels"].(map[string]any)
	require.Equal(t, "briquettes-controller", labels["app.kubernetes.io/name"])
	pod := template["spec"].(map[string]any)
	require.Equal(t, "trial-controller", pod["serviceAccountName"])
	containers := pod["containers"].([]any)
	require.Len(t, containers, 1)
	require.Equal(t, "controller", containers[0].(map[string]any)["name"])
	require.Equal(t, []any{"controller"}, containers[0].(map[string]any)["args"])
	require.Contains(t, containers[0].(map[string]any)["env"], map[string]any{"name": "KAGENT_URL", "value": "http://kagent-controller.kagent.svc:8083"})
	find(t, resources, "RoleBinding", "trial-controller")
	role := find(t, resources, "Role", "trial-controller")
	require.Equal(t, []string{"agents", "harnesses", "agenttemplates", "modelconfigs", "egresspolicies", "sandboxtemplates"}, role.Rules[0].Resources)
	require.Equal(t, []string{"list", "watch"}, role.Rules[0].Verbs)
	require.Equal(t, []string{"configmaps"}, role.Rules[1].Resources)
	require.Equal(t, []string{"list", "watch"}, role.Rules[1].Verbs)
}

func fluxExampleValues(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "examples", "flux", "briquettes.yaml"))
	require.NoError(t, err)
	release := find(t, decodeResources(t, body), "HelmRelease", "briquettes")
	values, ok := release.Spec["values"].(map[string]any)
	require.True(t, ok, "Flux example must supply chart values")
	data, err := json.Marshal(values)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "flux-values.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

func TestChartFluxExample(t *testing.T) {
	values := fluxExampleValues(t)
	helm(t, "lint", "--strict", "briquettes", "-f", values)
	resources := decodeResources(t, helm(t, "template", "example", "briquettes", "--namespace", "example", "-f", values))
	server := find(t, resources, "RemoteMCPServer", "briquettes")
	require.Equal(t, "example", server.Metadata.Namespace)
	for _, r := range resources {
		require.NotEqual(t, "ConfigMap", r.Kind)
	}
}
