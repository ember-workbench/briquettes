// Package kagent projects namespace-scoped kagent resources into Briquettes.
package kagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	api "github.com/kagent-dev/kagent/go/api/v1alpha3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	clientcache "k8s.io/client-go/tools/cache"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	metrics "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/controller-runtime/pkg/source"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/logging"
)

const (
	discoveryInterval  = time.Minute
	promptLibraryValue = "true"
	controllerName     = "agent-catalogue"
	disabledAddress    = "0"
	// Serialize Agent writes and Harness relinking on the elected leader.
	catalogueWorkers = 1
	inventoryTimeout = 30 * time.Second
	changeTimeout    = 15 * time.Second
)

// Commands commits a projection or archives a confirmed absence.
type Commands interface {
	ApplyDiscovery(context.Context, []agents.MCPServer) error
	ApplyLibrary(context.Context, string, *agents.PromptLibrary) error
	ApplyAgent(context.Context, string, *agents.Agent) error
	ApplyTemplate(context.Context, string, *agents.AgentTemplate) error
	ApplyModel(context.Context, string, *agents.ModelConfig) error
	ApplyPolicy(context.Context, string, *agents.EgressPolicy) error
	ApplyHarness(context.Context, string, *agents.Harness) error
	ApplySandboxTemplate(context.Context, string, *agents.SandboxTemplate) error
}

// Inventory supplies keys that may have disappeared while offline.
type Inventory interface {
	Active(context.Context, string) ([]agents.Key, error)
}

// Options scopes the cache and leadership to the deployment namespace.
func Options(namespace, lease string) (ctrl.Options, error) {
	if namespace == "" || lease == "" {
		return ctrl.Options{}, errors.New("catalogue namespace and lease required")
	}
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		return ctrl.Options{}, err
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		return ctrl.Options{}, err
	}
	return ctrl.Options{
		Scheme: scheme,
		Cache: cache.Options{
			DefaultNamespaces:           map[string]cache.Config{namespace: {}},
			ReaderFailOnMissingInformer: true,
			// Filter both LIST and WATCH at the API server, before the cache.
			ByObject: map[client.Object]cache.ByObject{
				&corev1.ConfigMap{}: {Label: labels.SelectorFromSet(labels.Set{api.PromptLibraryLabel: promptLibraryValue})},
			},
		},
		LeaderElection:          true,
		LeaderElectionNamespace: namespace,
		LeaderElectionID:        lease,
		Metrics:                 metrics.Options{BindAddress: disabledAddress},
		HealthProbeBindAddress:  disabledAddress,
	}, nil
}

// ToolDiscovery supplies the complete list visible to the controller.
type ToolDiscovery interface {
	ListToolServers(context.Context, *apiv1.ListToolServersRequest, ...grpc.CallOption) (*apiv1.ListToolServersResponse, error)
}

// Register adds watches and a one-shot leader startup source. The manager
// owns their lifetime and waits for cache sync before running the worker.
func Register(mgr manager.Manager, namespace string, inventory Inventory, commands Commands, tools ToolDiscovery) error {
	startup := make(chan event.TypedGenericEvent[agents.Key])
	if err := mgr.Add(manager.RunnableFunc(func(ctx context.Context) error {
		defer close(startup)
		read, cancel := context.WithTimeout(ctx, inventoryTimeout)
		keys, err := inventory.Active(read, namespace)
		cancel()
		if err != nil {
			return fmt.Errorf("load active catalogue keys: %w", err)
		}
		keys = append(keys, agents.Key{Kind: agents.DiscoveryKind, Name: namespace})
		for _, key := range keys {
			select {
			case startup <- event.TypedGenericEvent[agents.Key]{Object: key}:
			case <-ctx.Done():
				return nil
			}
		}
		return nil
	})); err != nil {
		return err
	}
	seed := source.TypedChannel(startup, handler.TypedEnqueueRequestsFromMapFunc(func(_ context.Context, key agents.Key) []agents.Key { return []agents.Key{key} }))
	enqueue := func(kind agents.Kind) handler.TypedEventHandler[client.Object, agents.Key] {
		return handler.TypedEnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []agents.Key {
			return []agents.Key{{Kind: kind, Name: obj.GetName()}}
		})
	}
	return builder.TypedControllerManagedBy[agents.Key](mgr).
		Named(controllerName).
		WithOptions(controller.TypedOptions[agents.Key]{MaxConcurrentReconciles: catalogueWorkers}).
		Watches(&api.Agent{}, enqueue(agents.AgentKind)).
		Watches(&api.Harness{}, enqueue(agents.HarnessKind)).
		Watches(&api.SandboxTemplate{}, enqueue(agents.SandboxTemplateKind)).
		Watches(&api.AgentTemplate{}, enqueue(agents.TemplateKind)).
		Watches(&api.ModelConfig{}, enqueue(agents.ModelKind)).
		Watches(&api.EgressPolicy{}, enqueue(agents.PolicyKind)).
		Watches(&corev1.ConfigMap{}, enqueue(agents.LibraryKind)).
		WatchesRawSource(seed).
		Complete(&reconciler{mgr.GetCache(), namespace, commands, tools})
}

type reconciler struct {
	cache     client.Reader
	namespace string
	commands  Commands
	tools     ToolDiscovery
}

// Reconcile retries failures via the controller queue, except on shutdown.
func (r *reconciler) Reconcile(ctx context.Context, key agents.Key) (reconcile.Result, error) {
	ctx = logging.NewContext(ctx, slog.String("namespace", r.namespace), slog.String("kind", string(key.Kind)), slog.String("name", key.Name))
	ctx, cancel := context.WithTimeout(ctx, changeTimeout)
	defer cancel()
	err := r.apply(ctx, key)
	if err == nil {
		slog.DebugContext(ctx, "catalogue reconciled")
		if key.Kind == agents.DiscoveryKind {
			return reconcile.Result{RequeueAfter: discoveryInterval}, nil
		}
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return reconcile.Result{}, nil
	}
	if err != nil {
		// The manager logs returned errors. Keep driver and resource payloads private.
		return reconcile.Result{}, &changeError{key, err}
	}
	return reconcile.Result{}, nil
}

type changeError struct {
	key   agents.Key
	cause error
}

// Error identifies the failed key without exposing provider or SQL payloads.
func (e *changeError) Error() string {
	operation := "apply observation"
	var failure *sourceError
	if errors.As(e.cause, &failure) {
		operation = failure.operation
	}
	category := "failed"
	switch {
	case errors.Is(e.cause, context.DeadlineExceeded), status.Code(e.cause) == codes.DeadlineExceeded, apierrors.IsTimeout(e.cause):
		category = "timeout"
	case status.Code(e.cause) == codes.PermissionDenied, status.Code(e.cause) == codes.Unauthenticated, apierrors.IsForbidden(e.cause), apierrors.IsUnauthorized(e.cause):
		category = "access denied"
	case errors.Is(e.cause, apperr.ErrUnavailable), status.Code(e.cause) == codes.Unavailable:
		category = "unavailable"
	case errors.Is(e.cause, apperr.ErrInvalid):
		category = "invalid observation"
	}
	return fmt.Sprintf("reconcile %s %q: %s: %s", e.key.Kind, e.key.Name, operation, category)
}

// Unwrap preserves the underlying failure for classification.
func (e *changeError) Unwrap() error { return e.cause }

// sourceError identifies a source operation independently of its private payload.
type sourceError struct {
	operation string
	cause     error
}

func (e *sourceError) Error() string { return e.operation }
func (e *sourceError) Unwrap() error { return e.cause }

// lookup reserves a nil UUID for a confirmed cache miss.
func (r *reconciler) lookup(ctx context.Context, address client.ObjectKey, obj client.Object) (uuid.UUID, error) {
	if err := r.cache.Get(ctx, address, obj); err != nil {
		if apierrors.IsNotFound(err) {
			return uuid.Nil, nil
		}
		return uuid.Nil, &sourceError{"read informer cache", err}
	}
	id, err := uuid.Parse(string(obj.GetUID()))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("invalid resource UID: %w", apperr.ErrInvalid)
	}
	return id, nil
}

func (r *reconciler) apply(ctx context.Context, key agents.Key) error {
	address := client.ObjectKey{Namespace: r.namespace, Name: key.Name}
	switch key.Kind {
	case agents.DiscoveryKind:
		return r.discover(ctx)
	case agents.AgentKind:
		var obj api.Agent
		id, err := r.lookup(ctx, address, &obj)
		if err != nil {
			return err
		}
		if id == uuid.Nil {
			return r.commands.ApplyAgent(ctx, key.Name, nil)
		}
		source := obj.Spec.Template
		if (source.Ref == nil) == (source.Inline == nil) || (source.Ref != nil && source.Ref.Name == "") {
			return fmt.Errorf("expected exactly one inline or named AgentTemplate: %w", apperr.ErrInvalid)
		}
		return r.commands.ApplyAgent(ctx, key.Name, agent(id, &obj))
	case agents.SandboxTemplateKind:
		return applyResource(ctx, r, address, &api.SandboxTemplate{}, sandboxTemplate, r.commands.ApplySandboxTemplate)
	case agents.HarnessKind:
		return applyResource(ctx, r, address, &api.Harness{}, harness, r.commands.ApplyHarness)
	case agents.TemplateKind:
		return applyResource(ctx, r, address, &api.AgentTemplate{}, template, r.commands.ApplyTemplate)
	case agents.ModelKind:
		return applyResource(ctx, r, address, &api.ModelConfig{}, model, r.commands.ApplyModel)
	case agents.LibraryKind:
		return applyResource(ctx, r, address, &corev1.ConfigMap{}, library, r.commands.ApplyLibrary)
	case agents.PolicyKind:
		return applyResource(ctx, r, address, &api.EgressPolicy{}, policy, r.commands.ApplyPolicy)
	default:
		return fmt.Errorf("unknown catalogue kind %q", key.Kind)
	}
}

// Only a confirmed cache miss reaches a command as a nil projection.
func applyResource[T client.Object, D any](ctx context.Context, r *reconciler, address client.ObjectKey, obj T, project func(uuid.UUID, T) *D, apply func(context.Context, string, *D) error) error {
	id, err := r.lookup(ctx, address, obj)
	if err != nil {
		return err
	}
	if id == uuid.Nil {
		return apply(ctx, address.Name, nil)
	}
	return apply(ctx, address.Name, project(id, obj))
}

// discover reads the authorized aggregate once. Only a complete response
// can establish that a previously visible endpoint has disappeared.
func (r *reconciler) discover(ctx context.Context) error {
	response, err := r.tools.ListToolServers(ctx, &apiv1.ListToolServersRequest{})
	if err != nil {
		return &sourceError{"list MCP servers", err}
	}
	if response == nil {
		return fmt.Errorf("missing discovery response: %w", apperr.ErrInvalid)
	}
	var servers []agents.MCPServer
	for _, item := range response.ToolServers {
		namespace, name, err := clientcache.SplitMetaNamespaceKey(item.GetRef())
		if err != nil {
			return fmt.Errorf("parse MCP server reference: %w: %w", apperr.ErrInvalid, err)
		}
		if namespace == "" || name == "" {
			return fmt.Errorf("invalid MCP server reference: %w", apperr.ErrInvalid)
		}
		if namespace != r.namespace {
			continue
		}
		server := agents.MCPServer{Name: name, GroupKind: item.GetGroupKind()}
		for _, tool := range item.GetDiscoveredTools() {
			server.Tools = append(server.Tools, agents.MCPTool{Name: tool.GetName(), Description: tool.GetDescription()})
		}
		servers = append(servers, server)
	}
	return r.commands.ApplyDiscovery(ctx, servers)
}
