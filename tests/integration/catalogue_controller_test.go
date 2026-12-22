//go:build integration

package integration

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	api "github.com/kagent-dev/kagent/go/api/v1alpha3"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentadapter "github.com/ember-workbench/briquettes/internal/agents/kagent"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

const (
	catalogueCRDs  = "testdata/kagent-crds"
	envtestAssets  = "KUBEBUILDER_ASSETS"
	envtestVersion = "1.35.0"
)

// Fail the first startup deletion. No watch event can rescue that key.
type retryCatalogue struct {
	agentadapter.Commands
	failed atomic.Bool
}

func (c *retryCatalogue) ApplyAgent(ctx context.Context, name string, a *agents.Agent) error {
	if a == nil && c.failed.CompareAndSwap(false, true) {
		return errors.New("temporary persistence failure")
	}
	return c.Commands.ApplyAgent(ctx, name, a)
}

func catalogueManager(t *testing.T) (ctrl.Manager, client.Client) {
	t.Helper()
	assets, err := envtest.SetupEnvtestDefaultBinaryAssetsDirectory()
	require.NoError(t, err)
	env := &envtest.Environment{
		UseExistingCluster:          ptr.To(false),
		CRDDirectoryPaths:           []string{catalogueCRDs},
		ErrorIfCRDPathMissing:       true,
		DownloadBinaryAssets:        os.Getenv(envtestAssets) == "",
		DownloadBinaryAssetsVersion: envtestVersion,
		BinaryAssetsDirectory:       assets,
	}
	cfg, err := env.Start()
	// A CRD install failure can leave a running control plane.
	if env.Config != nil {
		t.Cleanup(func() { require.NoError(t, env.Stop()) })
	}
	require.NoError(t, err)

	opts, err := agentadapter.Options("default", "catalogue-test")
	require.NoError(t, err)
	require.True(t, opts.LeaderElection)

	// Each test has a separate API server, but controller-runtime tracks names process-wide.
	opts.Controller.SkipNameValidation = ptr.To(true)
	mgr, err := ctrl.NewManager(cfg, opts)
	require.NoError(t, err)
	writer, err := client.New(cfg, client.Options{Scheme: opts.Scheme})
	require.NoError(t, err)
	return mgr, writer
}

const catalogueWait = 15 * time.Second
const cataloguePoll = 50 * time.Millisecond

func runCatalogue(t *testing.T, mgr ctrl.Manager, inventory agentadapter.Inventory, commands agentadapter.Commands) {
	t.Helper()
	require.NoError(t, agentadapter.Register(mgr, "default", inventory, commands, catalogueTools{}))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- mgr.Start(ctx) }()
	t.Cleanup(func() { cancel(); require.NoError(t, <-done) })
}

func TestCatalogueControllerAssignments(t *testing.T) {
	mgr, writer := catalogueManager(t)
	const namespace = "default"
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	transactions := postgres.NewTransactions(pool)
	service := agents.NewService(namespace, agentdb.NewRepository(pool), transactions)
	queries := agentdb.NewQueries(pool)
	require.NoError(t, service.ApplyAgent(ctx, "gone", &agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "runtime"}))
	commands := &retryCatalogue{Commands: service}
	runCatalogue(t, mgr, queries, commands)
	for _, configuration := range []struct{ name, description string }{
		{"reviewer", "Reviews changes"},
		{"updated-reviewer", "Reviews updated changes"},
	} {
		template := &api.AgentTemplate{ObjectMeta: metav1.ObjectMeta{Name: configuration.name, Namespace: namespace}}
		template.Spec.Description = configuration.description
		require.NoError(t, writer.Create(ctx, template))
	}
	a := &api.Agent{ObjectMeta: metav1.ObjectMeta{Name: "review", Namespace: namespace}}
	a.Spec.HarnessRef.Name = "runtime"
	a.Spec.Template.Ref = &corev1.LocalObjectReference{Name: "reviewer"}
	require.NoError(t, writer.Create(ctx, a))
	require.Eventually(t, func() bool {
		tx, err := transactions.Begin(ctx)
		if err != nil {
			return false
		}
		defer transactions.Rollback(tx)
		ids, err := queries.ActiveAgentIDs(tx, namespace, []string{"review", "gone"})
		return err == nil && len(ids) == 1 && uuid.UUID(ids["review"]).String() == string(a.UID)
	}, catalogueWait, cataloguePoll)
	require.True(t, commands.failed.Load())

	// Exercise provider metadata through projection, persistence and both profile reads.
	checkReadiness := func(want agents.Readiness, description string) {
		t.Helper()
		require.Eventually(t, func() bool {
			profile, err := queries.GetAgent(ctx, namespace, agents.ID(uuid.MustParse(string(a.UID))))
			if err != nil || profile.Summary.Readiness != want || profile.Summary.Description != description || !profile.ConfigurationAvailable {
				return false
			}
			list, err := queries.ListAgents(ctx, namespace, false)
			return err == nil && len(list) == 1 && list[0].Readiness == want && list[0].Description == description
		}, catalogueWait, cataloguePoll)
	}
	require.Equal(t, int64(1), a.Generation)
	a.Status.ObservedGeneration = 1
	a.Status.Conditions = []metav1.Condition{{
		Type: "Ready", Status: "True", Reason: "Prepared",
		ObservedGeneration: 1, LastTransitionTime: metav1.Now(),
	}}
	require.NoError(t, writer.Status().Update(ctx, a))
	checkReadiness(agents.Ready, "Reviews changes")
	a.Spec.Template.Ref.Name = "updated-reviewer"
	require.NoError(t, writer.Update(ctx, a))
	require.Equal(t, int64(2), a.Generation)
	checkReadiness(agents.Pending, "Reviews updated changes")
	a.Status.ObservedGeneration = 2
	a.Status.Conditions[0].ObservedGeneration = 2
	require.NoError(t, writer.Status().Update(ctx, a))
	checkReadiness(agents.Ready, "Reviews updated changes")
	sandbox := &api.SandboxTemplate{ObjectMeta: metav1.ObjectMeta{Name: "development", Namespace: namespace}}
	sandbox.Spec.Workload.Image = "example.com/development@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	sandbox.Spec.Substrate.WorkerPoolRef.Name = "pool"
	sandbox.Spec.Substrate.SnapshotPolicy.Location = "s3://test"
	require.NoError(t, writer.Create(ctx, sandbox))
	templateID := uuid.MustParse(string(sandbox.UID))
	require.Eventually(t, func() bool {
		template, err := queries.GetSandboxTemplate(ctx, namespace, templateID)
		return err == nil && !template.Archived && template.Readiness == agents.Unknown
	}, catalogueWait, cataloguePoll)
	sandbox.Status.ObservedGeneration = sandbox.Generation
	sandbox.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: "False", Reason: "Preparing", ObservedGeneration: sandbox.Generation, LastTransitionTime: metav1.Now()}}
	require.NoError(t, writer.Status().Update(ctx, sandbox))
	require.Eventually(t, func() bool {
		template, err := queries.GetSandboxTemplate(ctx, namespace, templateID)
		return err == nil && template.Readiness == agents.Pending
	}, catalogueWait, cataloguePoll)
	sandbox.Status.Conditions[0].Status = "True"
	sandbox.Status.Conditions[0].Reason = "Prepared"
	require.NoError(t, writer.Status().Update(ctx, sandbox))
	require.Eventually(t, func() bool {
		template, err := queries.GetSandboxTemplate(ctx, namespace, templateID)
		return err == nil && template.Readiness == agents.Ready
	}, catalogueWait, cataloguePoll)
	require.NoError(t, writer.Delete(ctx, sandbox))
	require.Eventually(t, func() bool {
		template, err := queries.GetSandboxTemplate(ctx, namespace, templateID)
		return err == nil && template.Archived
	}, catalogueWait, cataloguePoll)

}

// watchObservations records what the controller delivers at its command boundary.
type watchObservations struct{ observations sync.Map }

func (*watchObservations) Active(context.Context, string) ([]agents.Key, error) { return nil, nil }
func (w *watchObservations) ApplyAgent(_ context.Context, name string, value *agents.Agent) error {
	w.observations.Store(agents.Key{Kind: agents.AgentKind, Name: name}, value)
	return nil
}

func (w *watchObservations) ApplySandboxTemplate(_ context.Context, name string, value *agents.SandboxTemplate) error {
	w.observations.Store(agents.Key{Kind: agents.SandboxTemplateKind, Name: name}, value)
	return nil
}

func (w *watchObservations) ApplyHarness(_ context.Context, name string, value *agents.Harness) error {
	w.observations.Store(agents.Key{Kind: agents.HarnessKind, Name: name}, value)
	return nil
}

func (w *watchObservations) ApplyTemplate(_ context.Context, name string, value *agents.AgentTemplate) error {
	w.observations.Store(agents.Key{Kind: agents.TemplateKind, Name: name}, value)
	return nil
}

func (w *watchObservations) ApplyModel(_ context.Context, name string, value *agents.ModelConfig) error {
	w.observations.Store(agents.Key{Kind: agents.ModelKind, Name: name}, value)
	return nil
}

func (w *watchObservations) ApplyPolicy(_ context.Context, name string, value *agents.EgressPolicy) error {
	w.observations.Store(agents.Key{Kind: agents.PolicyKind, Name: name}, value)
	return nil
}

func (w *watchObservations) ApplyLibrary(_ context.Context, name string, value *agents.PromptLibrary) error {
	w.observations.Store(agents.Key{Kind: agents.LibraryKind, Name: name}, value)
	return nil
}

func (w *watchObservations) ApplyDiscovery(_ context.Context, servers []agents.MCPServer) error {
	w.observations.Store(agents.Key{Kind: agents.DiscoveryKind, Name: "default"}, servers)
	return nil
}

func observed[T any](t *testing.T, w *watchObservations, kind agents.Kind, name string, matches func(T) bool) {
	t.Helper()
	require.Eventually(t, func() bool {
		value, ok := w.observations.Load(agents.Key{Kind: kind, Name: name})
		if !ok {
			return false
		}
		return matches(value.(T))
	}, catalogueWait, cataloguePoll, "%s %s", kind, name)
}

func TestCatalogueControllerWatches(t *testing.T) {
	ctx := t.Context()
	const namespace = "default"
	mgr, writer := catalogueManager(t)
	const otherNamespace = "outside"
	require.NoError(t, writer.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: otherNamespace}}))
	outside := &api.AgentTemplate{ObjectMeta: metav1.ObjectMeta{Name: "unrelated", Namespace: otherNamespace}}
	outside.Spec.Description = "outside the catalogue"
	require.NoError(t, writer.Create(ctx, outside))
	const promptLabel = "kagent.dev/prompt-library"
	library := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "instructions", Namespace: namespace},
		Data:       map[string]string{"system": "unlabelled"},
	}
	require.NoError(t, writer.Create(ctx, library))
	for _, meta := range []metav1.ObjectMeta{
		{Name: "excluded", Namespace: namespace, Labels: map[string]string{promptLabel: "false"}},
		{Name: "outside", Namespace: otherNamespace, Labels: map[string]string{promptLabel: "true"}},
	} {
		require.NoError(t, writer.Create(ctx, &corev1.ConfigMap{ObjectMeta: meta, Data: map[string]string{"system": "excluded"}}))
	}
	w := &watchObservations{}
	runCatalogue(t, mgr, w, w)
	observed(t, w, agents.DiscoveryKind, namespace, func(s []agents.MCPServer) bool { return len(s) == 1 && s[0].Name == "empty" })
	var cached api.AgentTemplateList
	require.NoError(t, mgr.GetCache().List(ctx, &cached))
	require.Empty(t, cached.Items)
	var maps corev1.ConfigMapList
	require.NoError(t, mgr.GetCache().List(ctx, &maps))
	require.Empty(t, maps.Items)
	meta := func(name string) metav1.ObjectMeta { return metav1.ObjectMeta{Name: name, Namespace: namespace} }
	a := &api.Agent{ObjectMeta: meta("review")}
	a.Spec.HarnessRef.Name = "runtime"
	a.Spec.EgressPolicyRefs = []api.EgressPolicyReference{{Name: "git"}}
	a.Spec.Template.Ref = &corev1.LocalObjectReference{Name: "reviewer"}
	require.NoError(t, writer.Create(ctx, a))
	h := &api.Harness{ObjectMeta: meta("runtime")}
	h.Spec.Codex = &api.CodexHarness{}
	h.Spec.Substrate.WorkerPoolRef.Name = "pool"
	h.Spec.Substrate.SnapshotPolicy.Location = "s3://test"
	require.NoError(t, writer.Create(ctx, h))
	template := &api.AgentTemplate{ObjectMeta: meta("reviewer")}
	template.Spec.Description = "Checks code"
	template.Spec.Tools = []api.ToolBinding{
		{MCP: &api.MCPToolBinding{Server: api.MCPServerReference{Name: "empty"}, Tools: []string{"pending"}, RequireApproval: true}},
		{SubAgent: &api.SubAgentToolBinding{Name: "helper", Description: "Review", TemplateRef: &corev1.LocalObjectReference{Name: "child"}}},
	}
	template.Spec.SystemPromptFrom = &api.ConfigMapKeyReference{Name: "instructions", Key: "system"}
	template.Spec.PromptTemplate = &api.AgentTemplatePromptTemplateSpec{DataSources: []api.AgentTemplatePromptSource{{Name: "instructions", Alias: "shared"}}}
	template.Spec.ModelConfig = &api.ModelConfigReference{Name: "fast"}
	require.NoError(t, writer.Create(ctx, template))
	model := &api.ModelConfig{ObjectMeta: meta("fast")}
	model.Spec.Provider = api.ModelProviderOllama
	model.Spec.Model = "small"
	model.Spec.DefaultHeaders = map[string]string{"Authorization": "private-header"}
	require.NoError(t, writer.Create(ctx, model))
	observed(t, w, agents.HarnessKind, "runtime", func(h *agents.Harness) bool { return h != nil && h.Runtime == "codex" })
	observed(t, w, agents.TemplateKind, "reviewer", func(v *agents.AgentTemplate) bool {
		return v != nil && v.Description == "Checks code" && len(v.Subagents) == 1 && v.Subagents[0].Mode == "Handoff"
	})
	observed(t, w, agents.ModelKind, "fast", func(m *agents.ModelConfig) bool { return m != nil && m.Model == "small" })
	model.Status.SecretHash = "private-hash"
	model.Status.ObservedGeneration = 3
	require.NoError(t, writer.Status().Update(ctx, model))
	a.Status.ObservedGeneration = 2
	now := metav1.Now()
	a.Status.Conditions = []metav1.Condition{
		{Type: "Ready", Status: "True", Reason: "Prepared", LastTransitionTime: now},
		{Type: "EgressPoliciesApplied", Status: "False", Reason: "EgressPolicyNotFound", LastTransitionTime: now},
	}
	require.NoError(t, writer.Status().Update(ctx, a))
	observed(t, w, agents.AgentKind, "review", func(a *agents.Agent) bool { return a != nil && a.ObservedGeneration == 2 && len(a.Conditions) == 2 })
	observed(t, w, agents.ModelKind, "fast", func(m *agents.ModelConfig) bool { return m != nil && m.ObservedGeneration == 3 })
	policy := &api.EgressPolicy{ObjectMeta: meta("git")}
	policy.Spec.Destinations = []api.EgressDestination{{
		Origin: "https://git.example.org",
		Rules: []api.EgressRule{{
			Header: "Authorization",
			Prefix: ptr.To("private-prefix"),
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "private-secret"},
				Key:                  "private-key",
			},
		}},
	}}
	require.NoError(t, writer.Create(ctx, policy))
	observed(t, w, agents.PolicyKind, "git", func(p *agents.EgressPolicy) bool { return p != nil && len(p.Destinations) == 1 })
	checkPrompt := func(want string) {
		t.Helper()
		observed(t, w, agents.LibraryKind, library.Name, func(l *agents.PromptLibrary) bool {
			if want == "" {
				return l == nil
			}
			return l != nil && len(l.Entries) == 1 && l.Entries["system"] == want
		})
	}
	library.Labels = map[string]string{promptLabel: "true"}
	library.Data["system"] = "first"
	library.BinaryData = map[string][]byte{"ignore": []byte("binary")}
	require.NoError(t, writer.Update(ctx, library))
	checkPrompt("first")
	library.Data["system"] = "second"
	require.NoError(t, writer.Update(ctx, library))
	checkPrompt("second")
	library.Labels = nil
	library.Data["system"] = "do not copy"
	require.NoError(t, writer.Update(ctx, library))
	checkPrompt("")
	require.NoError(t, mgr.GetCache().List(ctx, &maps))
	require.Empty(t, maps.Items)
	independent := &corev1.ConfigMap{ObjectMeta: meta("standalone"), Data: map[string]string{"system": "unreferenced"}}
	independent.Labels = map[string]string{promptLabel: "true"}
	require.NoError(t, writer.Create(ctx, independent))
	observed(t, w, agents.LibraryKind, "standalone", func(l *agents.PromptLibrary) bool { return l != nil && l.Entries["system"] == "unreferenced" })
	require.NoError(t, writer.Delete(ctx, template))
	observed(t, w, agents.TemplateKind, "reviewer", func(v *agents.AgentTemplate) bool { return v == nil })

}

type catalogueTools struct{}

func (catalogueTools) ListToolServers(context.Context, *apiv1.ListToolServersRequest, ...grpc.CallOption) (*apiv1.ListToolServersResponse, error) {
	return &apiv1.ListToolServersResponse{ToolServers: []*apiv1.ToolServer{{Ref: "default/empty", GroupKind: "RemoteMCPServer.api.kagent.dev"}}}, nil
}
