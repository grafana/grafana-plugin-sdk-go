package simple

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/health"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/metrics"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var _ app.Provider = &AppProvider{}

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
//
// App serves admission (validation and mutation), conversion and custom routes for its kinds, and runs
// the runnables added with AddRunnable. It does not watch or reconcile kinds: v3 has no Kubernetes
// watch. Change events are meant to reach apps through a resourcebus client (see the resourcebus
// package), which does not exist yet; until then, an app that needs to react to changes adds a
// runnable that does so.
type App struct {
	runner        *app.MultiRunner
	namedRunners  map[string]app.Runnable
	kinds         map[string]AppManagedKind
	gvrToGVK      map[string]string
	internalKinds map[string]resource.Kind
	cfg           AppConfig
	converters    map[string]Converter
	customRoutes  map[string]AppCustomRouteHandler
	handler       http.Handler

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
	// Name is the app's name.
	Name         string
	ManagedKinds []AppManagedKind
	Converters   map[schema.GroupKind]Converter
	// Handler serves custom routes through the plugin adapter using full API paths.
	// When nil, the adapter uses CallCustomRoute.
	Handler http.Handler
	// VersionedCustomRoutes is a map of version string => custom route handlers for
	// custom routes attached at the version level rather than attached to a specific kind.
	// Custom route paths for each version should not conflict with plural names of kinds for the version.
	VersionedCustomRoutes map[string]AppVersionRouteHandlers
	// MetricsConfig is the configuration for prometheus metrics emitted by the App's admission chain
	// (validate, mutate, convert, custom route), which are registered with prometheus.DefaultRegisterer.
	// If not provided, a default config with an empty namespace will be used.
	MetricsConfig metrics.Config
}

// AppManagedKind is a Kind and associated functionality used by an App.
//
// It has no Reconciler or Watcher: v3 does not watch kinds. Change events are meant to come back
// through a resourcebus client (see the resourcebus package).
type AppManagedKind struct {
	// Kind is the resource.Kind being managed. This is equivalent to a kubernetes GroupVersionKind
	Kind resource.Kind
	// Validator is an optional ValidatingAdmissionController for the Kind. It will be run only for validation
	// of this specific version.
	Validator KindValidator
	// Mutator is an optional MutatingAdmissionController for the Kind. It will be run only for mutation
	// of this specific version.
	Mutator KindMutator
	// CustomRoutes are an optional map of subresource paths to a route handler.
	// If supported by the runner, calls to these subresources on this particular version will call this handler.
	CustomRoutes AppCustomRouteHandlers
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
//
//nolint:funlen
func NewApp(config AppConfig) (*App, error) {
	a := &App{
		runner:        app.NewMultiRunner(),
		namedRunners:  make(map[string]app.Runnable),
		kinds:         make(map[string]AppManagedKind),
		gvrToGVK:      make(map[string]string),
		internalKinds: make(map[string]resource.Kind),
		converters:    make(map[string]Converter),
		customRoutes:  make(map[string]AppCustomRouteHandler),
		cfg:           config,
		handler:       config.Handler,
	}
	// Create admission chain metrics
	mcfg := config.MetricsConfig
	a.admissionLatency = metrics.Register(prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace:                       mcfg.Namespace,
		Subsystem:                       "admission",
		Name:                            "request_duration_seconds",
		Help:                            "Time (in seconds) spent processing admission requests.",
		Buckets:                         metrics.LatencyBuckets,
		NativeHistogramBucketFactor:     mcfg.NativeHistogramBucketFactor,
		NativeHistogramMaxBucketNumber:  mcfg.NativeHistogramMaxBucketNumber,
		NativeHistogramMinResetDuration: time.Hour,
	}, []string{"operation", "group", "kind", "version", "action", "status"}))
	a.admissionTotal = metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "admission",
		Name:      "requests_total",
		Help:      "Total number of admission requests.",
	}, []string{"operation", "group", "kind", "version", "action", "status"}))
	a.admissionInflight = metrics.Register(prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "admission",
		Name:      "inflight_requests",
		Help:      "Current number of in-flight admission requests.",
	}, []string{"operation", "group", "kind", "version"}))
	a.conversionLatency = metrics.Register(prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace:                       mcfg.Namespace,
		Subsystem:                       "conversion",
		Name:                            "request_duration_seconds",
		Help:                            "Time (in seconds) spent processing conversion requests.",
		Buckets:                         metrics.LatencyBuckets,
		NativeHistogramBucketFactor:     mcfg.NativeHistogramBucketFactor,
		NativeHistogramMaxBucketNumber:  mcfg.NativeHistogramMaxBucketNumber,
		NativeHistogramMinResetDuration: time.Hour,
	}, []string{"group", "kind", "source_version", "target_version", "status"}))
	a.conversionTotal = metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "conversion",
		Name:      "requests_total",
		Help:      "Total number of conversion requests.",
	}, []string{"group", "kind", "source_version", "target_version", "status"}))
	a.conversionInflight = metrics.Register(prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "conversion",
		Name:      "inflight_requests",
		Help:      "Current number of in-flight conversion requests.",
	}, []string{"group", "kind", "source_version", "target_version"}))
	a.customRouteLatency = metrics.Register(prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace:                       mcfg.Namespace,
		Subsystem:                       "custom_route",
		Name:                            "request_duration_seconds",
		Help:                            "Time (in seconds) spent processing custom route requests.",
		Buckets:                         metrics.LatencyBuckets,
		NativeHistogramBucketFactor:     mcfg.NativeHistogramBucketFactor,
		NativeHistogramMaxBucketNumber:  mcfg.NativeHistogramMaxBucketNumber,
		NativeHistogramMinResetDuration: time.Hour,
	}, []string{"group", "method", "path", "kind", "status"}))
	a.customRouteTotal = metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "custom_route",
		Name:      "requests_total",
		Help:      "Total number of custom route requests.",
	}, []string{"group", "method", "path", "kind", "status"}))
	a.customRouteInflight = metrics.Register(prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: mcfg.Namespace,
		Subsystem: "custom_route",
		Name:      "inflight_requests",
		Help:      "Current number of in-flight custom route requests.",
	}, []string{"group", "method", "path", "kind"}))
	for _, kind := range config.ManagedKinds {
		err := a.manageKind(kind)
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

// Runner returns a resource.Runnable() that runs all custom runners added via AddRunnable. The returned resource.Runnable also implements metrics.Provider, allowing the caller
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

// NamedRunners implements app.NamedRunnerProvider. It contains the runnables added via AddNamedRunnable.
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
	return nil
}

// RegisterKindConverter adds a converter for a GroupKind, which will then be processed on Convert calls
func (a *App) RegisterKindConverter(groupKind schema.GroupKind, converter Converter) {
	a.converters[groupKind.String()] = converter
}

func (a *App) HealthChecks() []health.Check {
	checks := make([]health.Check, 0) //nolint:prealloc

	checks = append(checks, a.runner.HealthChecks()...)

	return checks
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
	converted, err := converter.Convert(RawKind{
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

func (*App) customRouteHandlerKey(gvk schema.GroupVersionKind, method string, path string, scope resource.SchemaScope) string {
	if len(path) > 0 && path[0] == '/' {
		path = path[1:]
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s", scope, gvk.Group, gvk.Version, gvk.Kind, strings.ToUpper(method), path)
}

func gvk(group, version, kind string) string {
	return fmt.Sprintf("%s/%s/%s", group, version, kind)
}

func gvr(group, version, plural string) string {
	return fmt.Sprintf("%s/%s/%s", group, version, plural)
}
