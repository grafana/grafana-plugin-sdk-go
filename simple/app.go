package simple

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/health"
	"github.com/grafana/grafana-plugin-sdk-go/v3/k8s"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/metrics"
	"github.com/grafana/grafana-plugin-sdk-go/v3/operator"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var _ app.Provider = &AppProvider{}

type Converter k8s.Converter

// AppProvider is a simple implementation of app.Provider which returns AppManifest when Manifest is called,
// and calls NewAppFunc when NewApp is called.
type AppProvider struct {
	AppManifest       app.Manifest
	AppSpecificConfig app.SpecificConfig
	NewAppFunc        func(config app.Config) (app.App, error)
}

// Manifest returns the AppManifest in the AppProvider
func (p *AppProvider) Manifest() app.Manifest {
	return p.AppManifest
}

func (p *AppProvider) SpecificConfig() app.SpecificConfig {
	return p.AppSpecificConfig
}

// NewApp calls NewAppFunc and returns the result
func (p *AppProvider) NewApp(settings app.Config) (app.App, error) {
	return p.NewAppFunc(settings)
}

// NewAppProvider is a convenience method for creating a new AppProvider
func NewAppProvider(manifest app.Manifest, cfg app.SpecificConfig, newAppFunc func(cfg app.Config) (app.App, error)) *AppProvider {
	return &AppProvider{
		AppManifest:       manifest,
		AppSpecificConfig: cfg,
		NewAppFunc:        newAppFunc,
	}
}

var _ app.App = &App{}

// KindMutator is an interface which describes an object which can mutate a kind, used in AppManagedKind
type KindMutator interface {
	Mutate(context.Context, *app.AdmissionRequest) (*app.MutatingResponse, error)
}

// KindValidator is an interface which describes an object which can validate a kind, used in AppManagedKind
type KindValidator interface {
	Validate(context.Context, *app.AdmissionRequest) error
}

// Mutator is a simple implementation of KindMutator, which calls MutateFunc when Mutate is called
type Mutator struct {
	MutateFunc func(context.Context, *app.AdmissionRequest) (*app.MutatingResponse, error)
}

// Mutate calls MutateFunc and returns the result, if MutateFunc is non-nil (otherwise it returns nil, nil)
func (m *Mutator) Mutate(ctx context.Context, req *app.AdmissionRequest) (*app.MutatingResponse, error) {
	if m.MutateFunc != nil {
		return m.MutateFunc(ctx, req)
	}
	return nil, nil
}

// Validator is a simple implementation of KindValidator, which calls ValidateFunc when Validate is called
type Validator struct {
	ValidateFunc func(context.Context, *app.AdmissionRequest) error
}

// Validate calls ValidateFunc and returns the result, if ValidateFunc is non-nil (otherwise it returns nil)
func (v *Validator) Validate(ctx context.Context, req *app.AdmissionRequest) error {
	if v.ValidateFunc != nil {
		return v.ValidateFunc(ctx, req)
	}
	return nil
}

// App is a simple, opinionated implementation of app.App.
// It must be created with NewApp to be valid.
type App struct {
	informerController *operator.InformerController
	runner             *app.MultiRunner
	namedRunners       map[string]app.Runnable
	clientGenerator    resource.ClientGenerator
	kinds              map[string]AppManagedKind
	gvrToGVK           map[string]string
	internalKinds      map[string]resource.Kind
	cfg                AppConfig
	converters         map[string]Converter
	customRoutes       map[string]AppCustomRouteHandler
	patcher            *k8s.DynamicPatcher
	collectors         []prometheus.Collector
	handler            http.Handler
	watches            sharedWatches

	// Admission metrics (validate/mutate)
	admissionLatency  *prometheus.HistogramVec
	admissionTotal    *prometheus.CounterVec
	admissionInflight *prometheus.GaugeVec

	// Conversion metrics
	conversionLatency  *prometheus.HistogramVec
	conversionTotal    *prometheus.CounterVec
	conversionInflight *prometheus.GaugeVec

	// Custom route metrics
	customRouteLatency  *prometheus.HistogramVec
	customRouteTotal    *prometheus.CounterVec
	customRouteInflight *prometheus.GaugeVec
}

// AppConfig is the configuration used by App
type AppConfig struct {
	Name       string
	KubeConfig rest.Config
	// ClientGenerator is the ClientGenerator to use when constructing informers.
	// It is optional and will default to k8s.NewClientRegistry(KubeConfig, k8s.DefaultClientConfig()) if not present.
	ClientGenerator resource.ClientGenerator
	InformerConfig  AppInformerConfig
	ManagedKinds    []AppManagedKind
	UnmanagedKinds  []AppUnmanagedKind
	Converters      map[schema.GroupKind]Converter
	// Handler serves custom routes through the plugin adapter using full API paths.
	// When nil, the adapter uses CallCustomRoute.
	Handler http.Handler
	// VersionedCustomRoutes is a map of version string => custom route handlers for
	// custom routes attached at the version level rather than attached to a specific kind.
	// Custom route paths for each version should not conflict with plural names of kinds for the version.
	VersionedCustomRoutes map[string]AppVersionRouteHandlers
	// DiscoveryRefreshInterval is the interval at which the API discovery cache should be refreshed.
	// This is primarily used by the DynamicPatcher in the OpinionatedWatcher/OpinionatedReconciler
	// for sending finalizer add/remove patches to the latest version of the kind.
	// This defaults to 10 minutes.
	DiscoveryRefreshInterval time.Duration
	// MetricsConfig is the configuration for prometheus metrics emitted by the App's admission chain
	// (validate, mutate, convert, custom route). If not provided, a default config with an empty namespace will be used.
	MetricsConfig metrics.Config
}

// InformerSupplier is a function which creates an operator.Informer for a kind, given a ClientGenerator and
// InformerOptions. It is an alias: the type lives in operator, so wiring which does not use simple.App can take and
// return one without importing this package.
type InformerSupplier = operator.InformerSupplier

// DefaultInformerSupplier is a default InformerSupplier function which creates a basic operator.KubernetesBasedInformer.
// Note: This supplier does NOT respect WatchListPageSize or UseWatchList configuration.
// For memory-optimized informers that support these options, use OptimizedInformerSupplier instead.
var DefaultInformerSupplier = func(
	kind resource.Kind, clients resource.ClientGenerator, options operator.InformerOptions,
) (operator.Informer, error) {
	client, err := clients.ClientFor(kind)
	if err != nil {
		return nil, err
	}

	if options.ResourceKind == "" {
		options.ResourceKind = kind.GroupVersionKind().String()
	}

	inf, err := operator.NewKubernetesBasedInformer(kind, client, options)
	if err != nil {
		return nil, err
	}

	return operator.NewConcurrentInformerFromOptions(inf, options)
}

// OptimizedInformerSupplier is an InformerSupplier that uses CustomCacheInformer and respects
// all configuration in InformerOptions, including UseWatchList and WatchListPageSize.
// This supplier provides better memory efficiency for large-scale watches (>10K objects).
//
// Experimental: This API is experimental and may change in future releases.
//
// Recommended for:
//   - Watching cluster-scoped resources (e.g., namespaces, nodes)
//   - Watching large numbers of objects (>10K)
//   - Environments with memory constraints
//
// Configuration tips:
//   - Set WatchListPageSize to 5000-10000 for optimal memory usage
//   - Set UseWatchList to true on Kubernetes 1.27+ for streaming support
//   - Both can be combined: WatchListPageSize provides fallback pagination if UseWatchList is not available
var OptimizedInformerSupplier = func(
	kind resource.Kind, clients resource.ClientGenerator, options operator.InformerOptions,
) (operator.Informer, error) {
	client, err := clients.ClientFor(kind)
	if err != nil {
		return nil, err
	}

	if options.ResourceKind == "" {
		options.ResourceKind = kind.GroupVersionKind().String()
	}

	store := cache.NewStore(cache.DeletionHandlingMetaNamespaceKeyFunc)
	lw := operator.NewListerWatcher(client, kind, options.ListWatchOptions)

	inf := operator.NewCustomCacheInformer(store, lw, kind, operator.CustomCacheInformerOptions{
		InformerOptions: options,
	})

	return operator.NewConcurrentInformerFromOptions(inf, options)
}

// AppInformerConfig contains configuration for the App's internal operator.InformerController
type AppInformerConfig struct {
	// InformerOptions are the options for the informer.
	InformerOptions operator.InformerOptions
	// RetryPolicy is the policy for retrying events.
	RetryPolicy operator.RetryPolicy
	// RetryDequeuePolicy is the policy for dequeuing events.
	RetryDequeuePolicy operator.RetryDequeuePolicy
	// FinalizerSupplier is used to generate the finalizer for the kind.
	FinalizerSupplier operator.FinalizerSupplier
	// InProgressFinalizerSupplier is used to generate the "in-progress" finalizer used by opinionated adds,
	// before the "normal" finalizer (provided by FinalizerSupplier) is applied when the add completes successfully.
	// By default, this is "<app name>-wip"
	InProgressFinalizerSupplier operator.FinalizerSupplier
	// InformerSupplier can be set to specify a function for creating informers for kinds.
	// If left unset, DefaultInformerSupplier will be used, which builds the API watch.
	//
	// It is given each kind's declared needs as InformerOptions.WatchNeeds, so a supplier can both configure what it
	// builds and choose what to build; operator.NewSelectingInformerSupplier is one which chooses.
	InformerSupplier InformerSupplier
	// InformerSelector supplies the fallback flag along with the informer. When set, it takes precedence over
	// InformerSupplier. Use operator.NewInformerSelector to include fallback status in selection reports.
	InformerSelector operator.InformerSelector
	// OnInformerSelected reports the selected informer after the app registers it.
	OnInformerSelected func(operator.InformerSelection)
	// RetryProcessorConfig enables the concurrent retry processor when non-nil.
	// When set, a RetryProcessor is created and its Prometheus metrics are included in PrometheusCollectors().
	RetryProcessorConfig *operator.RetryProcessorConfig
	// MetricsConfig controls the namespace and histogram settings for Prometheus metrics.
	// Metrics are always created; an empty Namespace produces unprefixed metric names.
	MetricsConfig metrics.Config
}

// AppManagedKind is a Kind and associated functionality used by an App.
type AppManagedKind struct {
	// Kind is the resource.Kind being managed. This is equivalent to a kubernetes GroupVersionKind
	Kind resource.Kind
	// Reconciler is an optional reconciler to run for this Kind. Only one version of a Kind should have a Reconciler,
	// otherwise, duplicate events will be received.
	Reconciler operator.Reconciler
	// Watcher is an optional Watcher to run for this Kind. Only one version of a Kind should have a Watcher,
	// otherwise, duplicate events will be received.
	Watcher operator.ResourceWatcher
	// Validator is an optional ValidatingAdmissionController for the Kind. It will be run only for validation
	// of this specific version.
	Validator KindValidator
	// Mutator is an optional MutatingAdmissionController for the Kind. It will be run only for mutation
	// of this specific version.
	Mutator KindMutator
	// CustomRoutes are an optional map of subresource paths to a route handler.
	// If supported by the runner, calls to these subresources on this particular version will call this handler.
	CustomRoutes AppCustomRouteHandlers
	// ReconcileOptions are the options to use for running the Reconciler or Watcher for the Kind, if one exists.
	ReconcileOptions BasicReconcileOptions
}

// AppUnmanagedKind is a Kind which an App does not manage, but still may want to watch or reconcile as part of app functionality
type AppUnmanagedKind struct {
	// Kind is the resource.Kind the App has an interest in, but does not manage.
	Kind resource.Kind
	// Reconciler is an optional reconciler to run for this Kind.
	Reconciler operator.Reconciler
	// Watcher is an optional Watcher to run for this Kind.
	Watcher operator.ResourceWatcher
	// ReconcileOptions are the options to use for running the Reconciler or Watcher for the Kind, if one exists.
	ReconcileOptions UnmanagedKindReconcileOptions
}

type UnmanagedKindReconcileOptions struct {
	// Namespace is the namespace to use in the ListWatch request
	Namespace string
	// LabelFilters are any label filters to apply to the ListWatch request
	LabelFilters []string
	// FieldSelectors are any field selector filters to apply to the ListWatch request
	FieldSelectors []string
	// UseOpinionated should be set to true to wrap the Watcher or Reconciler in its opinionated variant.
	// If true, the app must have permission to add finalizers to the unmanaged Kind, and if
	// the AppUnmanagedKind is ever removed from the app, the finalizers added should be cleaned up.
	UseOpinionated bool
	// WatchNeeds is what the Reconciler or Watcher needs of the changes it is watched by. The App hands it to the
	// supplier building this kind's informer, as the operator.InformerOptions field of the same name, and checks
	// what was built against it. Its zero value needs live deliveries carrying the whole object, every instance
	// receiving all of them, which is what the API watch gives a kind today.
	//
	// Experimental: this API may change in a minor release.
	WatchNeeds operator.WatchOptions
}

// BasicReconcileOptions are settings for the ListWatch and informer setup for a reconciliation loop
type BasicReconcileOptions struct {
	// Namespace is the namespace to use in the ListWatch request
	Namespace string
	// LabelFilters are any label filters to apply to the ListWatch request
	LabelFilters []string
	// FieldSelectors are any field selector filters to apply to the ListWatch request
	FieldSelectors []string
	// UsePlain can be set to true to avoid wrapping the Reconciler or Watcher in its Opinionated variant.
	UsePlain bool
	// WatchNeeds is what the Reconciler or Watcher needs of the changes it is watched by. The App hands it to the
	// supplier building this kind's informer, as the operator.InformerOptions field of the same name, and checks
	// what was built against it. Its zero value needs live deliveries carrying the whole object, every instance
	// receiving all of them, which is what the API watch gives a kind today.
	//
	// Experimental: this API may change in a minor release.
	WatchNeeds operator.WatchOptions
}

type AppCustomRouteMethod string

const (
	AppCustomRouteMethodConnect AppCustomRouteMethod = http.MethodConnect
	AppCustomRouteMethodDelete  AppCustomRouteMethod = http.MethodDelete
	AppCustomRouteMethodGet     AppCustomRouteMethod = http.MethodGet
	AppCustomRouteMethodHead    AppCustomRouteMethod = http.MethodHead
	AppCustomRouteMethodOptions AppCustomRouteMethod = http.MethodOptions
	AppCustomRouteMethodPatch   AppCustomRouteMethod = http.MethodPatch
	AppCustomRouteMethodPost    AppCustomRouteMethod = http.MethodPost
	AppCustomRouteMethodPut     AppCustomRouteMethod = http.MethodPut
	AppCustomRouteMethodTrace   AppCustomRouteMethod = http.MethodTrace
)

type AppCustomRoute struct {
	Method AppCustomRouteMethod
	Path   string
}

type AppVersionRoute struct {
	Namespaced bool
	Path       string
	Method     AppCustomRouteMethod
}

type AppCustomRouteHandler func(context.Context, app.CustomRouteResponseWriter, *app.CustomRouteRequest) error

type AppCustomRouteHandlers map[AppCustomRoute]AppCustomRouteHandler

type AppVersionRouteHandlers map[AppVersionRoute]AppCustomRouteHandler

// NewApp creates a new instance of App, managing the kinds provided in AppConfig.ManagedKinds.
// AppConfig MUST contain a valid KubeConfig to be valid.
// Watcher/Reconciler error handling, retry, and dequeue logic can be managed with AppConfig.InformerConfig.
//
//nolint:funlen
func NewApp(config AppConfig) (*App, error) {
	clients := config.ClientGenerator
	if clients == nil {
		clients = k8s.NewClientRegistry(config.KubeConfig, k8s.DefaultClientConfig())
	}
	controllerCfg := operator.DefaultInformerControllerConfig()
	if config.InformerConfig.RetryProcessorConfig != nil {
		controllerCfg.RetryProcessorConfig = config.InformerConfig.RetryProcessorConfig
	}
	controllerCfg.MetricsConfig = config.InformerConfig.MetricsConfig
	a := &App{
		informerController: operator.NewInformerController(controllerCfg),
		runner:             app.NewMultiRunner(),
		clientGenerator:    clients,
		kinds:              make(map[string]AppManagedKind),
		gvrToGVK:           make(map[string]string),
		internalKinds:      make(map[string]resource.Kind),
		converters:         make(map[string]Converter),
		customRoutes:       make(map[string]AppCustomRouteHandler),
		cfg:                config,
		collectors:         make([]prometheus.Collector, 0),
		handler:            config.Handler,
	}
	if provider, ok := clients.(metrics.Provider); ok {
		a.collectors = append(a.collectors, provider.PrometheusCollectors()...)
	}
	// Create admission chain metrics
	mcfg := config.MetricsConfig
	a.admissionLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace:                       mcfg.Namespace,
		Subsystem:                       "admission",
		Name:                            "request_duration_seconds",
		Help:                            "Time (in seconds) spent processing admission requests.",
		Buckets:                         metrics.LatencyBuckets,
		NativeHistogramBucketFactor:     mcfg.NativeHistogramBucketFactor,
		NativeHistogramMaxBucketNumber:  mcfg.NativeHistogramMaxBucketNumber,
		NativeHistogramMinResetDuration: time.Hour,
	}, []string{"operation", "group", "kind", "version", "action", "status"})
	a.admissionTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "admission",
		Name:      "requests_total",
		Help:      "Total number of admission requests.",
	}, []string{"operation", "group", "kind", "version", "action", "status"})
	a.admissionInflight = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "admission",
		Name:      "inflight_requests",
		Help:      "Current number of in-flight admission requests.",
	}, []string{"operation", "group", "kind", "version"})
	a.conversionLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace:                       mcfg.Namespace,
		Subsystem:                       "conversion",
		Name:                            "request_duration_seconds",
		Help:                            "Time (in seconds) spent processing conversion requests.",
		Buckets:                         metrics.LatencyBuckets,
		NativeHistogramBucketFactor:     mcfg.NativeHistogramBucketFactor,
		NativeHistogramMaxBucketNumber:  mcfg.NativeHistogramMaxBucketNumber,
		NativeHistogramMinResetDuration: time.Hour,
	}, []string{"group", "kind", "source_version", "target_version", "status"})
	a.conversionTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "conversion",
		Name:      "requests_total",
		Help:      "Total number of conversion requests.",
	}, []string{"group", "kind", "source_version", "target_version", "status"})
	a.conversionInflight = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "conversion",
		Name:      "inflight_requests",
		Help:      "Current number of in-flight conversion requests.",
	}, []string{"group", "kind", "source_version", "target_version"})
	a.customRouteLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace:                       mcfg.Namespace,
		Subsystem:                       "custom_route",
		Name:                            "request_duration_seconds",
		Help:                            "Time (in seconds) spent processing custom route requests.",
		Buckets:                         metrics.LatencyBuckets,
		NativeHistogramBucketFactor:     mcfg.NativeHistogramBucketFactor,
		NativeHistogramMaxBucketNumber:  mcfg.NativeHistogramMaxBucketNumber,
		NativeHistogramMinResetDuration: time.Hour,
	}, []string{"group", "method", "path", "kind", "status"})
	a.customRouteTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "custom_route",
		Name:      "requests_total",
		Help:      "Total number of custom route requests.",
	}, []string{"group", "method", "path", "kind", "status"})
	a.customRouteInflight = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "custom_route",
		Name:      "inflight_requests",
		Help:      "Current number of in-flight custom route requests.",
	}, []string{"group", "method", "path", "kind"})
	a.collectors = append(a.collectors,
		a.admissionLatency, a.admissionTotal, a.admissionInflight,
		a.conversionLatency, a.conversionTotal, a.conversionInflight,
		a.customRouteLatency, a.customRouteTotal, a.customRouteInflight,
	)

	if config.InformerConfig.InformerOptions.ErrorHandler != nil {
		a.informerController.ErrorHandler = config.InformerConfig.InformerOptions.ErrorHandler
	}
	if config.InformerConfig.RetryPolicy != nil {
		a.informerController.RetryPolicy = config.InformerConfig.RetryPolicy
	}
	if config.InformerConfig.RetryDequeuePolicy != nil {
		a.informerController.RetryDequeuePolicy = config.InformerConfig.RetryDequeuePolicy
	}
	discoveryRefresh := config.DiscoveryRefreshInterval
	if discoveryRefresh == 0 {
		discoveryRefresh = time.Minute * 10
	}
	p, err := k8s.NewDynamicPatcher(clients, discoveryRefresh)
	if err != nil {
		return nil, err
	}
	a.patcher = p
	for _, kind := range config.ManagedKinds {
		err := a.manageKind(kind)
		if err != nil {
			return nil, err
		}
	}
	for _, kind := range config.UnmanagedKinds {
		err := a.watchKind(kind)
		if err != nil {
			return nil, err
		}
	}
	for version, routeHandlers := range config.VersionedCustomRoutes {
		for info, handler := range routeHandlers {
			scope := resource.NamespacedScope
			if !info.Namespaced {
				scope = resource.ClusterScope
			}
			key := a.customRouteHandlerKey(schema.GroupVersionKind{
				Version: version,
			}, string(info.Method), info.Path, scope)
			if _, ok := a.customRoutes[key]; ok {
				return nil, fmt.Errorf("custom route '%s %s' already exists for version %s", info.Method, info.Path, version)
			}
			a.customRoutes[key] = handler
		}
	}
	for gk, converter := range config.Converters {
		a.RegisterKindConverter(gk, converter)
	}
	a.runner.AddRunnable(a.informerController)
	a.namedRunners = map[string]app.Runnable{RunnerNameInformers: a.informerController}
	return a, nil
}

// ValidateManifest can be called with app.ManifestData to validate that the current configuration and managed kinds
// fully cover the kinds and capabilities in the provided app.ManifestData. If the provided app.ManifestData
// contains a kind or a capability for a kind/version that is not covered by the app's currently managed kinds,
// an error will be returned. If the app's current managed kinds cover more than the provided app.ManifestData
// indicates, no error will be returned.
// This method can be used after initializing an app to verify it matches the loaded app.ManifestData from the app runner.
func (a *App) ValidateManifest(manifest app.ManifestData) error {
	for _, v := range manifest.Versions {
		for _, k := range v.Kinds {
			if _, ok := a.converters[schema.GroupKind{Group: manifest.Group, Kind: k.Kind}.String()]; !ok && k.Conversion {
				return fmt.Errorf("kind %s has conversion enabled but no converter is registered", k.Kind)
			}
			kind, ok := a.kinds[gvk(manifest.Group, v.Name, k.Kind)]
			if !ok {
				return fmt.Errorf("kind %s/%s exists in manifest but is not managed by the app", k.Kind, v.Name)
			}
			if k.Admission != nil && k.Admission.SupportsAnyValidation() && kind.Validator == nil {
				return fmt.Errorf("kind %s/%s supports validation but has no validator", k.Kind, v.Name)
			}
			if k.Admission != nil && k.Admission.SupportsAnyMutation() && kind.Mutator == nil {
				return fmt.Errorf("kind %s/%s supports mutation but has no mutator", k.Kind, v.Name)
			}
			// Check for the inverse
			if kind.Validator != nil && (k.Admission == nil || !k.Admission.SupportsAnyValidation()) {
				return fmt.Errorf("kind %s/%s does not support validation, but has a validator", k.Kind, v.Name)
			}
			if kind.Mutator != nil && (k.Admission == nil || !k.Admission.SupportsAnyMutation()) {
				return fmt.Errorf("kind %s/%s does not support mutation, but has a mutator", k.Kind, v.Name)
			}
		}
	}
	return nil
}

// ManagedKinds returns a slice of all Kinds managed by this App
func (a *App) ManagedKinds() []resource.Kind {
	kinds := make([]resource.Kind, 0, len(a.kinds))
	for _, k := range a.kinds {
		kinds = append(kinds, k.Kind)
	}
	return kinds
}

// ProvideRouteHandler returns the optional custom route handler from AppConfig.
func (a *App) ProvideRouteHandler() (http.Handler, error) {
	return a.handler, nil
}

// Runner returns a resource.Runnable() that runs the underlying operator.InformerController and all custom runners
// added via AddRunnable. The returned resource.Runnable also implements metrics.Provider, allowing the caller
// to gather prometheus.Collector objects used by all underlying runners.
// PrometheusCollectors returns all Collectors from this Runner, and only one or the other should be used
// to avoid duplicate metric registration.
func (a *App) Runner() app.Runnable {
	return a.runner
}

// AddRunnable adds an arbitrary resource.Runnable runner to the App, which will be encapsulated as part of Runner().Run().
// If the provided runner also implements metrics.Provider, PrometheusCollectors() will be called when called on Runner().
func (a *App) AddRunnable(runner app.Runnable) {
	a.runner.AddRunnable(runner)
}

const (
	// RunnerNameInformers is the name of the Runnable which runs the App's informers (and thus its reconcilers and watchers).
	RunnerNameInformers = "informers"
	// RunnerNameAll is reserved for running every runnable of the App, and cannot be used as a runnable name.
	RunnerNameAll = "all"
)

// AddNamedRunnable adds a Runnable to the App like AddRunnable, and additionally registers it under name,
// so that it can be run on its own (for example, by selecting it as the target of plugin.Run).
// It is still run as part of Runner(). It returns an error if the name is empty, reserved, or already in use.
func (a *App) AddNamedRunnable(name string, runner app.Runnable) error {
	if name == "" || name == RunnerNameAll {
		return fmt.Errorf("invalid runnable name %q", name)
	}
	if runner == nil {
		return errors.New("runnable cannot be nil")
	}
	if _, ok := a.namedRunners[name]; ok {
		return fmt.Errorf("runnable %q already exists", name)
	}
	a.namedRunners[name] = runner
	a.runner.AddRunnable(runner)
	return nil
}

// NamedRunners implements app.NamedRunnerProvider. It always contains RunnerNameInformers,
// plus any runnables added via AddNamedRunnable.
func (a *App) NamedRunners() map[string]app.Runnable {
	return a.namedRunners
}

// manageKind introduces a new kind to manage.
func (a *App) manageKind(kind AppManagedKind) error {
	if kind.Kind.Schema == nil {
		return errors.New("cannot manage an empty kind")
	}
	a.gvrToGVK[gvr(kind.Kind.Group(), kind.Kind.Version(), kind.Kind.Resource())] = gvk(kind.Kind.Group(), kind.Kind.Version(), kind.Kind.Kind())
	a.kinds[gvk(kind.Kind.Group(), kind.Kind.Version(), kind.Kind.Kind())] = kind
	// If there are custom routes, validate them
	for route, handler := range kind.CustomRoutes {
		if route.Method == "" {
			return errors.New("custom route cannot have an empty method")
		}
		if route.Path == "" {
			return errors.New("custom route cannot have an empty path")
		}
		if handler == nil {
			return errors.New("custom route cannot have a nil handler")
		}
		key := a.customRouteHandlerKey(kind.Kind.GroupVersionKind(), string(route.Method), route.Path, kind.Kind.Scope())
		if _, ok := a.customRoutes[key]; ok {
			return fmt.Errorf("custom route '%s %s' already exists", route.Method, route.Path)
		}
		a.customRoutes[key] = handler
	}
	if kind.Reconciler != nil || kind.Watcher != nil {
		return a.watchKind(AppUnmanagedKind{
			Kind:       kind.Kind,
			Reconciler: kind.Reconciler,
			Watcher:    kind.Watcher,
			ReconcileOptions: UnmanagedKindReconcileOptions{
				Namespace:      kind.ReconcileOptions.Namespace,
				LabelFilters:   kind.ReconcileOptions.LabelFilters,
				FieldSelectors: kind.ReconcileOptions.FieldSelectors,
				UseOpinionated: !kind.ReconcileOptions.UsePlain,
				WatchNeeds:     kind.ReconcileOptions.WatchNeeds,
			},
		})
	}
	return nil
}

// addInformerFor builds the informer for a kind the App manages or watches, and adds it to the controller.
func (a *App) addInformerFor(kind AppUnmanagedKind) error {
	opts := a.cfg.InformerConfig.InformerOptions
	if opts.MetricsConfig == (metrics.Config{}) {
		opts.MetricsConfig = a.cfg.InformerConfig.MetricsConfig
	}
	supplier := a.cfg.InformerConfig.InformerSupplier
	if supplier == nil {
		supplier = DefaultInformerSupplier
	}
	opts.WatchNeeds = kind.ReconcileOptions.WatchNeeds
	gvk := kind.Kind.GroupVersionKind()
	// All informers for this GVK can deliver to the handler that installs finalizers.
	opts.DisableResyncIgnore = opts.DisableResyncIgnore || a.hasOpinionatedHandlerFor(gvk)
	opts.ListWatchOptions = operator.ListWatchOptions{
		Namespace:      kind.ReconcileOptions.Namespace,
		LabelFilters:   kind.ReconcileOptions.LabelFilters,
		FieldSelectors: kind.ReconcileOptions.FieldSelectors,
	}
	return a.watches.register(gvk.String(), operator.InformerRequest{
		Kind:               kind.Kind,
		Clients:            a.clientGenerator,
		Supplier:           supplier,
		Selector:           a.cfg.InformerConfig.InformerSelector,
		OnInformerSelected: a.cfg.InformerConfig.OnInformerSelected,
		Options:            opts,
		Opinionated:        kind.ReconcileOptions.UseOpinionated,
		DiscardsResyncs:    kind.ReconcileOptions.UseOpinionated && kind.Watcher != nil,
	}, a.informerController.AddInformer)
}

func (a *App) hasOpinionatedHandlerFor(gvk schema.GroupVersionKind) bool {
	return slices.ContainsFunc(a.cfg.ManagedKinds, func(kind AppManagedKind) bool {
		return !kind.ReconcileOptions.UsePlain && (kind.Reconciler != nil || kind.Watcher != nil) &&
			kind.Kind.Schema != nil && kind.Kind.GroupVersionKind() == gvk
	}) || slices.ContainsFunc(a.cfg.UnmanagedKinds, func(kind AppUnmanagedKind) bool {
		return kind.ReconcileOptions.UseOpinionated && (kind.Reconciler != nil || kind.Watcher != nil) &&
			kind.Kind.Schema != nil && kind.Kind.GroupVersionKind() == gvk
	})
}

func (a *App) watchKind(kind AppUnmanagedKind) error {
	if kind.Kind.Schema == nil {
		return errors.New("cannot watch an empty kind")
	}
	if kind.Reconciler != nil && kind.Watcher != nil {
		return errors.New("please provide either Watcher or Reconciler, not both")
	}
	if kind.Reconciler != nil || kind.Watcher != nil {
		if err := a.addInformerFor(kind); err != nil {
			return err
		}
		if kind.Reconciler != nil {
			reconciler := kind.Reconciler
			if kind.ReconcileOptions.UseOpinionated {
				op, err := operator.NewOpinionatedReconciler(&watchPatcher{a.patcher.ForKind(kind.Kind.GroupVersionKind().GroupKind())}, a.getFinalizer(kind.Kind))
				if err != nil {
					return err
				}
				op.Wrap(kind.Reconciler)
				reconciler = op
			}
			err := a.informerController.AddReconciler(reconciler, kind.Kind.GroupVersionKind().String())
			if err != nil {
				return fmt.Errorf("could not add reconciler to controller: %w", err)
			}
		}
		if kind.Watcher != nil {
			watcher := kind.Watcher
			if kind.ReconcileOptions.UseOpinionated {
				op, err := operator.NewOpinionatedWatcher(kind.Kind, newWatcherPatcher(a.patcher, a.clientGenerator, kind.Kind), operator.OpinionatedWatcherConfig{
					Finalizer:           a.getFinalizer,
					InProgressFinalizer: a.getInProgressFinalizer,
				})
				if err != nil {
					return err
				}
				if cast, ok := kind.Watcher.(syncWatcher); ok {
					op.Wrap(cast, false)
					op.SyncFunc = cast.Sync
				} else {
					op.Wrap(kind.Watcher, true)
				}
				watcher = op
			}
			err := a.informerController.AddWatcher(watcher, kind.Kind.GroupVersionKind().String())
			if err != nil {
				return fmt.Errorf("could not add watcher to controller: %w", err)
			}
		}
	}
	return nil
}

// RegisterKindConverter adds a converter for a GroupKind, which will then be processed on Convert calls
func (a *App) RegisterKindConverter(groupKind schema.GroupKind, converter k8s.Converter) {
	a.converters[groupKind.String()] = converter
}

// PrometheusCollectors implements metrics.Provider and returns prometheus collectors used by the app for exposing metrics
// as well as all collectors that are part of all underlying runner logic, such as the runner returned by Runner().
// Attempting to register the Collectors returned by Runner().PrometheusCollectors in addition to the Collectors
// returned by this function will result in duplicate metrics.
func (a *App) PrometheusCollectors() []prometheus.Collector {
	return append(a.collectors, a.runner.PrometheusCollectors()...)
}

func (a *App) HealthChecks() []health.Check {
	checks := make([]health.Check, 0) //nolint:prealloc

	checks = append(checks, a.runner.HealthChecks()...)
	checks = append(checks, a.informerController.HealthChecks()...)

	return checks
}

// RegisterMetricsCollectors registers additional prometheus collectors for the app, in addition to those provided
// by any Runnables the app will run as part of Runner(). These additional prometheus collectors are exposed
// as a part of the list returned by PrometheusCollectors().
func (a *App) RegisterMetricsCollectors(collectors ...prometheus.Collector) {
	for _, c := range collectors {
		if !slices.Contains(a.collectors, c) {
			a.collectors = append(a.collectors, c)
		}
	}
}

// Validate implements app.App and handles Validating Admission Requests
func (a *App) Validate(ctx context.Context, req *app.AdmissionRequest) error {
	k, ok := a.kinds[gvk(req.Group, req.Version, req.Kind)]
	if !ok {
		// TODO: Default validator instead of ErrNotImplemented?
		return app.ErrNotImplemented
	}
	if k.Validator == nil {
		return app.ErrNotImplemented
	}
	logger := admissionLoggerFromContext(ctx, req).With("action", "validate")
	ctx = logging.Context(ctx, logger)
	inflightLabels := prometheus.Labels{
		"operation": "validate",
		"group":     req.Group,
		"kind":      req.Kind,
		"version":   req.Version,
	}
	a.admissionInflight.With(inflightLabels).Inc()
	start := time.Now()
	err := k.Validator.Validate(ctx, req)
	a.admissionInflight.With(inflightLabels).Dec()
	status := "success" //nolint:goconst
	if err != nil {
		status = "error" //nolint:goconst
	}
	labels := prometheus.Labels{
		"operation": "validate",
		"group":     req.Group,
		"kind":      req.Kind,
		"version":   req.Version,
		"action":    string(req.Action),
		"status":    status,
	}
	a.admissionLatency.With(labels).Observe(time.Since(start).Seconds())
	a.admissionTotal.With(labels).Inc()
	if err != nil {
		logger.With("error", err).Error("validation failed")
		return err
	}
	logger.Info("validation succeeded")
	return nil
}

// Mutate implements app.App and handles Mutating Admission Requests
func (a *App) Mutate(ctx context.Context, req *app.AdmissionRequest) (*app.MutatingResponse, error) {
	k, ok := a.kinds[gvk(req.Group, req.Version, req.Kind)]
	if !ok {
		// TODO: Default mutator instead of ErrNotImplemented?
		return nil, app.ErrNotImplemented
	}
	if k.Mutator == nil {
		return nil, app.ErrNotImplemented
	}
	logger := admissionLoggerFromContext(ctx, req).With("action", "mutate")
	ctx = logging.Context(ctx, logger)
	inflightLabels := prometheus.Labels{
		"operation": "mutate",
		"group":     req.Group,
		"kind":      req.Kind,
		"version":   req.Version,
	}
	a.admissionInflight.With(inflightLabels).Inc()
	start := time.Now()
	resp, err := k.Mutator.Mutate(ctx, req)
	a.admissionInflight.With(inflightLabels).Dec()
	status := "success" //nolint:goconst
	if err != nil {
		status = "error" //nolint:goconst
	}
	labels := prometheus.Labels{
		"operation": "mutate",
		"group":     req.Group,
		"kind":      req.Kind,
		"version":   req.Version,
		"action":    string(req.Action),
		"status":    status,
	}
	a.admissionLatency.With(labels).Observe(time.Since(start).Seconds())
	a.admissionTotal.With(labels).Inc()
	if err != nil {
		logger.With("error", err).Error("mutation failed")
		return nil, err
	}
	logger.Info("mutation succeeded")
	return resp, nil
}

// Convert implements app.App and handles resource conversion requests
func (a *App) Convert(ctx context.Context, req app.ConversionRequest) (*app.RawObject, error) {
	converter, ok := a.converters[req.SourceGVK.GroupKind().String()]
	if !ok {
		// Default conversion?
		return nil, app.ErrNotImplemented
	}
	logger := conversionLoggerFromContext(ctx, req)
	inflightLabels := prometheus.Labels{
		"group":          req.SourceGVK.Group,
		"kind":           req.SourceGVK.Kind,
		"source_version": req.SourceGVK.Version,
		"target_version": req.TargetGVK.Version,
	}
	a.conversionInflight.With(inflightLabels).Inc()
	start := time.Now()
	srcAPIVersion, _ := req.SourceGVK.ToAPIVersionAndKind()
	dstAPIVersion, _ := req.TargetGVK.ToAPIVersionAndKind()
	converted, err := converter.Convert(k8s.RawKind{
		Kind:       req.SourceGVK.Kind,
		APIVersion: srcAPIVersion,
		Group:      req.SourceGVK.Group,
		Version:    req.SourceGVK.Version,
		Raw:        req.Raw.Raw,
	}, dstAPIVersion)
	a.conversionInflight.With(inflightLabels).Dec()
	status := "success" //nolint:goconst
	if err != nil {
		status = "error" //nolint:goconst
	}
	labels := prometheus.Labels{
		"group":          req.SourceGVK.Group,
		"kind":           req.SourceGVK.Kind,
		"source_version": req.SourceGVK.Version,
		"target_version": req.TargetGVK.Version,
		"status":         status,
	}
	a.conversionLatency.With(labels).Observe(time.Since(start).Seconds())
	a.conversionTotal.With(labels).Inc()
	if err != nil {
		logger.With("error", err).Error("conversion failed")
		return nil, err
	}
	logger.Info("conversion succeeded")
	return &app.RawObject{
		Raw: converted,
	}, nil
}

// CallCustomRoute implements app.App and handles custom resource route requests
func (a *App) CallCustomRoute(ctx context.Context, writer app.CustomRouteResponseWriter, req *app.CustomRouteRequest) error {
	if req.ResourceIdentifier.Kind == "" && req.ResourceIdentifier.Plural == "" {
		scope := resource.NamespacedScope
		if req.ResourceIdentifier.Namespace == "" {
			scope = resource.ClusterScope
		}
		key := a.customRouteHandlerKey(schema.GroupVersionKind{Version: req.ResourceIdentifier.Version}, req.Method, req.Path, scope)
		if handler, ok := a.customRoutes[key]; ok {
			inflightLabels := a.customRouteInflightLabels(req)
			a.customRouteInflight.With(inflightLabels).Inc()
			start := time.Now()
			err := handleCustomRouteWithLogging(ctx, handler, writer, req)
			a.customRouteInflight.With(inflightLabels).Dec()
			a.observeCustomRoute(start, req, err)
			return err
		}
	}
	key := gvk(req.ResourceIdentifier.Group, req.ResourceIdentifier.Version, req.ResourceIdentifier.Kind)
	if req.ResourceIdentifier.Kind == "" {
		key = a.gvrToGVK[gvr(req.ResourceIdentifier.Group, req.ResourceIdentifier.Version, req.ResourceIdentifier.Plural)]
	}
	k, ok := a.kinds[key]
	if !ok {
		// TODO: still return the not found, or just return NotImplemented?
		return app.ErrCustomRouteNotFound
	}
	if handler, ok := a.customRoutes[a.customRouteHandlerKey(k.Kind.GroupVersionKind(), req.Method, req.Path, k.Kind.Scope())]; ok {
		inflightLabels := a.customRouteInflightLabels(req)
		a.customRouteInflight.With(inflightLabels).Inc()
		start := time.Now()
		err := handleCustomRouteWithLogging(ctx, handler, writer, req)
		a.customRouteInflight.With(inflightLabels).Dec()
		a.observeCustomRoute(start, req, err)
		return err
	}
	return app.ErrCustomRouteNotFound
}

func (*App) customRouteInflightLabels(req *app.CustomRouteRequest) prometheus.Labels {
	return prometheus.Labels{
		"group":  req.ResourceIdentifier.Group,
		"method": req.Method,
		"path":   req.Path,
		"kind":   req.ResourceIdentifier.Kind,
	}
}

func (a *App) observeCustomRoute(start time.Time, req *app.CustomRouteRequest, err error) {
	status := "success"
	if err != nil {
		status = "error"
	}
	labels := a.customRouteInflightLabels(req)
	labels["status"] = status
	a.customRouteLatency.With(labels).Observe(time.Since(start).Seconds())
	a.customRouteTotal.With(labels).Inc()
}

func (a *App) getFinalizer(sch resource.Schema) string {
	if a.cfg.InformerConfig.FinalizerSupplier != nil {
		return a.cfg.InformerConfig.FinalizerSupplier(sch)
	}
	if a.cfg.Name != "" {
		return fmt.Sprintf("%s-%s-finalizer", a.cfg.Name, sch.Plural())
	}
	return fmt.Sprintf("%s-finalizer", sch.Plural())
}

func (a *App) getInProgressFinalizer(sch resource.Schema) string {
	if a.cfg.InformerConfig.InProgressFinalizerSupplier != nil {
		return a.cfg.InformerConfig.InProgressFinalizerSupplier(sch)
	}
	if a.cfg.Name != "" {
		return fmt.Sprintf("%s-wip", a.cfg.Name)
	}
	return fmt.Sprintf("%s-wip", sch.Plural())
}

func (*App) customRouteHandlerKey(gvk schema.GroupVersionKind, method string, path string, scope resource.SchemaScope) string {
	if len(path) > 0 && path[0] == '/' {
		path = path[1:]
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s", scope, gvk.Group, gvk.Version, gvk.Kind, strings.ToUpper(method), path)
}

type syncWatcher interface {
	operator.ResourceWatcher
	Sync(ctx context.Context, object resource.Object) error
}

func gvk(group, version, kind string) string {
	return fmt.Sprintf("%s/%s/%s", group, version, kind)
}

func gvr(group, version, plural string) string {
	return fmt.Sprintf("%s/%s/%s", group, version, plural)
}

type k8sRunner interface {
	Run(<-chan struct{}) error
}

type k8sRunnable struct {
	runner k8sRunner
}

func (k *k8sRunnable) Run(ctx context.Context) error {
	return k.runner.Run(ctx.Done())
}

var _ operator.PatchClient = &watchPatcher{}

type watchPatcher struct {
	patcher *k8s.DynamicKindPatcher
}

type watcherPatcher struct {
	watchPatcher
	clients resource.ClientGenerator
	kind    resource.Kind
}

func newWatcherPatcher(patcher *k8s.DynamicPatcher, clients resource.ClientGenerator, kind resource.Kind) *watcherPatcher {
	return &watcherPatcher{
		patcher: patcher.ForKind(kind.GroupVersionKind().GroupKind()),
		clients: clients,
		kind:    kind,
	}
}

// Get reads the full object for a watcher callback using the watched version.
func (w *watcherPatcher) Get(ctx context.Context, id resource.Identifier) (resource.Object, error) {
	client, err := w.clients.ClientFor(w.kind)
	if err != nil {
		return nil, err
	}
	return client.Get(ctx, id)
}

func (w *watchPatcher) PatchInto(ctx context.Context, identifier resource.Identifier, req resource.PatchRequest, options resource.PatchOptions, into resource.Object) error {
	obj, err := w.patcher.Patch(ctx, identifier, req, options)
	if err != nil {
		return err
	}
	// This is only used to update the finalizers list, so we just need to update metadata
	into.SetCommonMetadata(obj.GetCommonMetadata())
	return nil
}

func (w *watchPatcher) GetInto(ctx context.Context, identifier resource.Identifier, into resource.Object) error {
	obj, err := w.patcher.Get(ctx, identifier)
	if err != nil {
		return err
	}
	into.SetCommonMetadata(obj.GetCommonMetadata())
	return nil
}
