package resourceclient

import (
	"bytes"
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/metrics"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

const (
	versionLabel = "grafana-app-sdk-resource-version"

	// AnnotationPrefix is the prefix used in annotations which contain grafana kind metadata
	AnnotationPrefix = "grafana.com/"

	// userAgent is sent with every request.
	userAgent = "grafana-plugin-sdk-go/v3"

	// maxResponseBytes limits how much of a response body is read.
	maxResponseBytes = 64 << 20
)

// groupVersionClient is the underlying client both Client and SchemalessClient use.
// It makes the requests for one API group and version, over plain HTTP.
type groupVersionClient struct {
	api              APIClient
	group            string
	version          string
	config           ClientConfig
	requestDurations *prometheus.HistogramVec
	totalRequests    *prometheus.CounterVec
}

// errNoName is returned for a call on one object that names none. Without a name the request
// would go to the collection: a get would list, and a delete would delete every object in it.
var errNoName = errors.New("an object name is required")

// requireName returns errNoName for an empty name.
func requireName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errNoName
	}
	return nil
}

// request describes one call to the API server.
type request struct {
	verb        string // the metrics verb, such as GET, LIST or CREATE
	method      string // the HTTP method
	namespace   string
	plural      string
	name        string
	subresource []string
	query       url.Values
	body        io.Reader
	contentType string
	headers     http.Header
	// metricsSubresource is the subresource label of the request metrics.
	metricsSubresource string
}

// path returns the request's path: /apis/<group>/<version> (or /api/<version> for the core group),
// then namespaces/<namespace>, <plural>, <name> and the subresource, each one when set.
func (g *groupVersionClient) path(r request) string {
	segments := []string{"apis", g.group, g.version}
	if g.group == "" {
		segments = []string{"api", g.version}
	}
	if strings.TrimSpace(r.namespace) != "" {
		segments = append(segments, "namespaces", r.namespace)
	}
	if r.plural != "" {
		segments = append(segments, r.plural)
		if r.name != "" {
			segments = append(segments, r.name)
		}
	}
	segments = append(segments, r.subresource...)
	var b strings.Builder
	for _, s := range segments {
		if s == "" {
			continue
		}
		b.WriteByte('/')
		b.WriteString(url.PathEscape(s))
	}
	if len(r.query) > 0 {
		b.WriteByte('?')
		b.WriteString(r.query.Encode())
	}
	return b.String()
}

// do sends r and returns the response body. A response outside 2xx is returned as an error from
// ParseKubernetesError, as is a failure to send the request.
func (g *groupVersionClient) do(ctx context.Context, spanName string, r request) ([]byte, error) {
	ctx, span := tracer().Start(ctx, spanName)
	defer span.End()
	logger := logging.FromContext(ctx)

	req, err := g.api.NewRequest(ctx, r.method, g.path(r), r.body)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if r.body != nil {
		contentType := r.contentType
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range r.headers {
		for _, vv := range v {
			req.Header.Add(k, vv)
		}
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", userAgent)
	}
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))

	subresource := r.metricsSubresource
	if subresource == "" {
		subresource = "spec"
	}
	logger.Debug("executing kubernetes request", "method", r.method, "url", req.URL.String())
	start := time.Now()
	sc := 0
	raw, err := g.send(req, &sc)
	g.logRequestDuration(time.Since(start), sc, r.verb, r.plural, subresource)
	g.incRequestCounter(sc, r.verb, r.plural, subresource)
	span.SetAttributes(
		attribute.Int("http.response.status_code", sc),
		attribute.String("http.request.method", r.method),
		attribute.String("server.address", req.URL.Hostname()),
		attribute.String("server.port", req.URL.Port()),
		attribute.String("url.full", req.URL.String()),
	)
	if err != nil {
		err = ParseKubernetesError(raw, sc, err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return raw, nil
}

// send sends req, setting *statusCode to the response status. A non-2xx response returns the
// body and an error.
func (g *groupVersionClient) send(req *http.Request, statusCode *int) ([]byte, error) {
	resp, err := g.api.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	*statusCode = resp.StatusCode
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return raw, apierrors.NewGenericServerResponse(resp.StatusCode, req.Method,
			schema.GroupResource{Group: g.group}, "", strings.TrimSpace(string(raw)), 0, true)
	}
	return raw, nil
}

func (g *groupVersionClient) get(ctx context.Context, identifier resource.Identifier, plural string,
	into runtime.Object, codec resource.Codec) error {
	if err := requireName(identifier.Name); err != nil {
		return err
	}
	raw, err := g.do(ctx, "kubernetes-get", request{
		verb: "GET", method: http.MethodGet, namespace: identifier.Namespace, plural: plural, name: identifier.Name,
	})
	if err != nil {
		return err
	}
	return codec.Read(bytes.NewReader(raw), into)
}

type metadataObject struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata"`
}

func (g *groupVersionClient) getMetadata(ctx context.Context, identifier resource.Identifier, plural string) (
	*metadataObject, error) {
	if err := requireName(identifier.Name); err != nil {
		return nil, err
	}
	raw, err := g.do(ctx, "kubernetes-getmetadata", request{
		verb: "GET", method: http.MethodGet, namespace: identifier.Namespace, plural: plural, name: identifier.Name,
	})
	if err != nil {
		return nil, err
	}
	md := metadataObject{}
	if err := json.Unmarshal(raw, &md, jsonv1.DefaultOptionsV1()); err != nil {
		return nil, fmt.Errorf("unable to unmarshal response body: %w", err)
	}
	return &md, nil
}

func dryRunQuery(dryRun bool) url.Values {
	if !dryRun {
		return nil
	}
	return url.Values{"dryRun": []string{"All"}}
}

func (g *groupVersionClient) create(
	ctx context.Context,
	plural string,
	obj runtime.Object,
	into runtime.Object,
	opts resource.CreateOptions,
	codec resource.Codec,
) error {
	m, err := addLabels(obj, map[string]string{
		versionLabel: g.version,
	})
	if err != nil {
		return err
	}
	buf := &bytes.Buffer{}
	if err := codec.Write(buf, obj); err != nil {
		return fmt.Errorf("error marshaling kubernetes JSON: %w", err)
	}
	raw, err := g.do(ctx, "kubernetes-create", request{
		verb: "CREATE", method: http.MethodPost, namespace: m.GetNamespace(), plural: plural,
		query: dryRunQuery(opts.DryRun), body: buf,
	})
	if err != nil {
		return err
	}
	return readInto(raw, into, codec)
}

func (g *groupVersionClient) update(
	ctx context.Context,
	plural string,
	obj runtime.Object,
	into runtime.Object,
	opts resource.UpdateOptions,
	codec resource.Codec,
) error {
	return g.put(ctx, "kubernetes-update", plural, "", obj, into, opts, codec)
}

func (g *groupVersionClient) updateSubresource(
	ctx context.Context,
	plural, subresource string,
	obj runtime.Object,
	into runtime.Object,
	opts resource.UpdateOptions,
	codec resource.Codec,
) error {
	return g.put(ctx, "kubernetes-update-subresource", plural, subresource, obj, into, opts, codec)
}

func (g *groupVersionClient) put(
	ctx context.Context,
	spanName, plural, subresource string,
	obj runtime.Object,
	into runtime.Object,
	opts resource.UpdateOptions,
	codec resource.Codec,
) error {
	if m, err := meta.Accessor(obj); err != nil {
		return err
	} else if err := requireName(m.GetName()); err != nil {
		return err
	}
	m, err := addLabels(obj, map[string]string{
		versionLabel: g.version,
	})
	if err != nil {
		return err
	}
	buf := &bytes.Buffer{}
	if err := codec.Write(buf, obj); err != nil {
		return fmt.Errorf("error marshaling kubernetes JSON: %w", err)
	}
	r := request{
		verb: "UPDATE", method: http.MethodPut, namespace: m.GetNamespace(), plural: plural, name: m.GetName(),
		query: dryRunQuery(opts.DryRun), body: buf, metricsSubresource: subresource,
	}
	if subresource != "" {
		r.subresource = []string{subresource}
	}
	raw, err := g.do(ctx, spanName, r)
	if err != nil {
		return err
	}
	return readInto(raw, into, codec)
}

func (g *groupVersionClient) patch(
	ctx context.Context,
	identifier resource.Identifier,
	plural string,
	patch resource.PatchRequest,
	into runtime.Object,
	opts resource.PatchOptions,
	codec resource.Codec,
) error {
	if err := requireName(identifier.Name); err != nil {
		return err
	}
	patchBytes, err := marshalJSONPatch(patch)
	if err != nil {
		return err
	}
	r := request{
		verb: "PATCH", method: http.MethodPatch, namespace: identifier.Namespace, plural: plural, name: identifier.Name,
		query: dryRunQuery(opts.DryRun), body: bytes.NewReader(patchBytes), contentType: string(types.JSONPatchType),
		metricsSubresource: opts.Subresource,
	}
	if opts.Subresource != "" {
		r.subresource = []string{opts.Subresource}
	}
	raw, err := g.do(ctx, "kubernetes-patch", r)
	if err != nil {
		return err
	}
	return readInto(raw, into, codec)
}

func (g *groupVersionClient) delete(ctx context.Context, identifier resource.Identifier, plural string, options resource.DeleteOptions) error {
	if err := requireName(identifier.Name); err != nil {
		return err
	}
	r := request{
		verb: "DELETE", method: http.MethodDelete, namespace: identifier.Namespace, plural: plural, name: identifier.Name,
	}
	deleteOptions := metav1.DeleteOptions{
		Kind:       "DeleteOptions",
		APIVersion: "meta.k8s.io/v1",
	}
	if options.Preconditions.ResourceVersion != "" || options.Preconditions.UID != "" {
		deleteOptions.Preconditions = &metav1.Preconditions{}
		if options.Preconditions.ResourceVersion != "" {
			deleteOptions.Preconditions.ResourceVersion = &options.Preconditions.ResourceVersion
		}
		if options.Preconditions.UID != "" {
			uid := types.UID(options.Preconditions.UID)
			deleteOptions.Preconditions.UID = &uid
		}
	}
	if options.PropagationPolicy != "" {
		policy := metav1.DeletionPropagation(options.PropagationPolicy)
		deleteOptions.PropagationPolicy = &policy
	}
	if deleteOptions.Preconditions != nil || deleteOptions.PropagationPolicy != nil {
		opts, err := json.Marshal(deleteOptions, jsonv1.DefaultOptionsV1())
		if err != nil {
			return fmt.Errorf("unable to marshal delete options: %w", err)
		}
		r.body = bytes.NewReader(opts)
	}
	_, err := g.do(ctx, "kubernetes-delete", r)
	return err
}

func (g *groupVersionClient) list(ctx context.Context, namespace, plural string, into resource.ListObject,
	options resource.ListOptions, itemParser func([]byte) (runtime.Object, error)) error {
	query := url.Values{}
	if len(options.LabelFilters) > 0 {
		query.Set("labelSelector", strings.Join(options.LabelFilters, ","))
	}
	if len(options.FieldSelectors) > 0 {
		query.Set("fieldSelector", strings.Join(options.FieldSelectors, ","))
	}
	if options.Limit > 0 {
		query.Set("limit", strconv.Itoa(options.Limit))
	}
	if options.Continue != "" {
		query.Set("continue", options.Continue)
	}
	if options.ResourceVersion != "" {
		query.Set("resourceVersion", options.ResourceVersion)
	}
	raw, err := g.do(ctx, "kubernetes-list", request{
		verb: "LIST", method: http.MethodGet, namespace: namespace, plural: plural, query: query,
	})
	if err != nil {
		return err
	}
	return rawToListWithParser(raw, into, itemParser)
}

func (g *groupVersionClient) customRouteRequest(ctx context.Context, namespace, plural, name string, opts resource.CustomRouteRequestOptions) ([]byte, error) {
	if plural != "" {
		// A subresource route belongs to one object.
		if err := requireName(name); err != nil {
			return nil, err
		}
	}
	p := opts.Path
	if opts.PathParams != nil {
		expanded, err := expandRoutePath(p, opts.PathParams)
		if err != nil {
			return nil, err
		}
		p = expanded
	}
	var subresource []string
	if p = strings.Trim(p, "/"); p != "" {
		subresource = strings.Split(p, "/")
	}
	r := request{
		verb: opts.Verb, method: opts.Verb, namespace: namespace, plural: plural, name: name,
		subresource: subresource, query: opts.Query, headers: opts.Headers, metricsSubresource: opts.Path,
	}
	if opts.Body != nil {
		r.body = opts.Body
		defer func() { _ = opts.Body.Close() }()
	}
	return g.do(ctx, "kubernetes-custom-route", r)
}

// readInto decodes raw into into with codec.
func readInto(raw []byte, into runtime.Object, codec resource.Codec) error {
	if err := codec.Read(bytes.NewReader(raw), into); err != nil {
		return fmt.Errorf("unable to convert kubernetes response to resource: %w", err)
	}
	return nil
}

func (g *groupVersionClient) incRequestCounter(statusCode int, verb, kind, subresource string) {
	if g.totalRequests == nil {
		return
	}
	g.totalRequests.WithLabelValues(strconv.Itoa(statusCode), verb, kind, subresource).Inc()
}

func (g *groupVersionClient) logRequestDuration(dur time.Duration, statusCode int, verb, kind, subresource string) {
	if g.requestDurations == nil {
		return
	}
	g.requestDurations.WithLabelValues(strconv.Itoa(statusCode), verb, kind, subresource).Observe(dur.Seconds())
}

// clientMetrics are the request metrics of the clients, registered with prometheus.DefaultRegisterer
// and shared by every client with the same MetricsConfig.
type clientMetrics struct {
	requestDurations *prometheus.HistogramVec
	totalRequests    *prometheus.CounterVec
}

func newClientMetrics(cfg ClientConfig) clientMetrics {
	return clientMetrics{
		requestDurations: metrics.Register(prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace:                       cfg.MetricsConfig.Namespace,
			Subsystem:                       "kubernetes_client",
			Name:                            "request_duration_seconds",
			Help:                            "Time (in seconds) spent serving HTTP requests.",
			Buckets:                         metrics.LatencyBuckets,
			NativeHistogramBucketFactor:     cfg.MetricsConfig.NativeHistogramBucketFactor,
			NativeHistogramMaxBucketNumber:  cfg.MetricsConfig.NativeHistogramMaxBucketNumber,
			NativeHistogramMinResetDuration: time.Hour,
		}, []string{"status_code", "verb", "kind", "subresource"})),
		totalRequests: metrics.Register(prometheus.NewCounterVec(prometheus.CounterOpts{
			Name:      "requests_total",
			Subsystem: "kubernetes_client",
			Namespace: cfg.MetricsConfig.Namespace,
			Help:      "Total number of kubernetes requests",
		}, []string{"status_code", "verb", "kind", "subresource"})),
	}
}

func (m clientMetrics) client(api APIClient, group, version string, cfg ClientConfig) *groupVersionClient {
	return &groupVersionClient{
		api:              api,
		group:            group,
		version:          version,
		config:           cfg,
		requestDurations: m.requestDurations,
		totalRequests:    m.totalRequests,
	}
}

var errNoAPIClient = errors.New("no APIClient: the client was created without one")

// addLabels adds labels to obj and returns its object metadata.
func addLabels(obj runtime.Object, labels map[string]string) (metav1.Object, error) {
	m, err := meta.Accessor(obj)
	if err != nil {
		return nil, err
	}
	l := m.GetLabels()
	if l == nil {
		l = make(map[string]string)
	}
	maps.Copy(l, labels)
	m.SetLabels(l)
	return m, nil
}
