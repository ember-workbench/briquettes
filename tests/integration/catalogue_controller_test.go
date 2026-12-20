//go:build integration

package integration

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	api "github.com/kagent-dev/kagent/go/api/v1alpha3"
	"github.com/stretchr/testify/require"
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

func TestCatalogueController(t *testing.T) {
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
	ctx := t.Context()
	const namespace = "default"
	opts, err := agentadapter.Options(namespace, "catalogue-test")
	require.NoError(t, err)
	require.True(t, opts.LeaderElection)

	require.NoError(t, corev1.AddToScheme(opts.Scheme))
	mgr, err := ctrl.NewManager(cfg, opts)
	require.NoError(t, err)
	writer, err := client.New(cfg, client.Options{Scheme: opts.Scheme})
	require.NoError(t, err)
	const otherNamespace = "outside"
	require.NoError(t, writer.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: otherNamespace}}))
	outside := &api.AgentTemplate{ObjectMeta: metav1.ObjectMeta{Name: "unrelated", Namespace: otherNamespace}}
	outside.Spec.Description = "outside the catalogue"
	require.NoError(t, writer.Create(ctx, outside))
	pool := testPool(t)
	service := agents.NewService(namespace, agentdb.NewRepository(pool), postgres.NewTransactions(pool))
	inventory := agentdb.NewQueries(pool)
	commands := &retryCatalogue{Commands: service}
	require.NoError(t, agentadapter.Register(mgr, namespace, inventory, commands))
	// The initial list is empty. Only the persisted key can reveal this deletion.
	require.NoError(t, service.ApplyAgent(ctx, "gone", &agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "runtime"}))
	run, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- mgr.Start(run) }()
	defer func() { cancel(); require.NoError(t, <-done) }()
	const wait = 15 * time.Second
	const poll = 50 * time.Millisecond
	require.Eventually(t, func() bool {
		keys, err := inventory.Active(ctx, namespace)
		return err == nil && len(keys) == 0
	}, wait, poll)
	require.True(t, commands.failed.Load())
	var cached api.AgentTemplateList
	require.NoError(t, mgr.GetCache().List(ctx, &cached))
	require.Empty(t, cached.Items)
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
	template.Spec.SystemPrompt = "private-prompt"
	template.Spec.ModelConfig = &api.ModelConfigReference{Name: "fast"}
	require.NoError(t, writer.Create(ctx, template))
	model := &api.ModelConfig{ObjectMeta: meta("fast")}
	model.Spec.Provider = api.ModelProviderOllama
	model.Spec.Model = "small"
	model.Spec.DefaultHeaders = map[string]string{"Authorization": "private-header"}
	require.NoError(t, writer.Create(ctx, model))
	var stored string
	checkLinked := func(agentGeneration, modelGeneration int) {
		t.Helper()
		require.Eventually(t, func() bool {
			var agentID, templateID, harnessID, modelID string
			err := pool.QueryRow(ctx, `
SELECT
    a.id::text,
    t.id::text,
    h.id::text,
    m.id::text,
    to_jsonb(t)::text || to_jsonb(m)::text
FROM agents AS a
JOIN agent_templates AS t ON t.id = a.agent_template_id
JOIN harnesses AS h ON h.id = a.harness_id
JOIN model_configs AS m ON m.id = t.model_config_id
WHERE a.archived_at IS NULL
  AND a.observed_generation = @agent_generation
  AND m.observed_generation = @model_generation
`, pgx.StrictNamedArgs{
				"agent_generation": agentGeneration,
				"model_generation": modelGeneration,
			}).Scan(&agentID, &templateID, &harnessID, &modelID, &stored)
			return err == nil && agentID == string(a.UID) && templateID == string(template.UID) && harnessID == string(h.UID) && modelID == string(model.UID)
		}, wait, poll)
	}
	checkLinked(0, 0)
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
	checkLinked(2, 3)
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
	var destinations string
	require.Eventually(t, func() bool {
		var uid string
		err := pool.QueryRow(ctx, `
SELECT
    p.id::text,
    p.destinations::text
FROM agents AS a
JOIN agent_egress_policy AS g ON g.agent_id = a.id
JOIN egress_policies AS p ON p.id = g.egress_policy_id
WHERE a.name = 'review'
  AND a.conditions @> '[{"type":"Ready","status":"True"}]'
  AND a.conditions @> '[{"type":"EgressPoliciesApplied","status":"False"}]'
`).Scan(&uid, &destinations)
		return err == nil && uid == string(policy.UID)
	}, wait, poll)
	require.JSONEq(t, `[{"origin":"https://git.example.org","headers":["Authorization"]}]`, destinations)
	var unexpected int
	require.NoError(t, pool.QueryRow(ctx, `
SELECT count(*)
FROM agent_templates
WHERE name = 'unrelated'
`).Scan(&unexpected))
	require.Zero(t, unexpected)
	require.NotContains(t, stored, "private-")
	require.Contains(t, stored, "Checks code")
	require.NoError(t, writer.Delete(ctx, template))
	require.Eventually(t, func() bool {
		var pending bool
		err := pool.QueryRow(ctx, `
SELECT agent_template_id IS NULL
FROM agents
WHERE agent_template_name = 'reviewer'
  AND archived_at IS NULL
`).Scan(&pending)
		return err == nil && pending
	}, wait, poll)
}
