package devserver

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// gvk is a group, version and kind. Empty fields are filled in from an object's apiVersion and
// kind.
type gvk struct {
	Group   string `json:"group,omitempty"`
	Version string `json:"version,omitempty"`
	Kind    string `json:"kind,omitempty"`
}

// objectMeta is what the dev server reads from an object: its type and identity.
type objectMeta struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Namespace       string `json:"namespace"`
		Name            string `json:"name"`
		ResourceVersion string `json:"resourceVersion"`
	} `json:"metadata"`
}

// readObject checks that raw is a JSON object, and returns it compacted, with its type and
// namespace. It returns nil for no object or null.
func readObject(raw jsontext.Value) ([]byte, objectMeta, error) {
	var meta objectMeta
	if len(raw) == 0 || raw.Kind() == 'n' {
		return nil, meta, nil
	}
	if raw.Kind() != '{' {
		return nil, meta, errors.New("must be a JSON object")
	}
	compact := raw.Clone()
	if err := compact.Compact(); err != nil {
		return nil, meta, err
	}
	if err := json.Unmarshal(compact, &meta); err != nil {
		return nil, meta, err
	}
	return compact, meta, nil
}

// fill sets the empty fields of g from an object's apiVersion ("group/version") and kind.
func (g gvk) fill(meta objectMeta) gvk {
	group, version, ok := strings.Cut(meta.APIVersion, "/")
	if !ok {
		group, version = "", meta.APIVersion
	}
	if g.Group == "" {
		g.Group = group
	}
	if g.Version == "" {
		g.Version = version
	}
	if g.Kind == "" {
		g.Kind = meta.Kind
	}
	return g
}

func (g gvk) proto() *pluginproto.GroupVersionKind {
	return pluginproto.GroupVersionKind_builder{Group: new(g.Group), Version: new(g.Version), Kind: new(g.Kind)}.Build()
}

// rawJSON returns b as JSON: b itself if it is valid JSON, or else a JSON string of it.
func rawJSON(b []byte) jsontext.Value {
	if v := jsontext.Value(b); len(b) > 0 && v.IsValid() {
		return v
	}
	s, _ := json.Marshal(string(b))
	return s
}

// statusJSON returns st in protobuf JSON, or nil for no status.
func statusJSON(st *pluginproto.StatusResult) (jsontext.Value, error) {
	if st == nil {
		return nil, nil
	}
	return protojson.Marshal(st)
}

// admissionRequest is the request of POST /api/admission.
type admissionRequest struct {
	// Operation is CREATE, UPDATE or DELETE. The default is CREATE.
	Operation string `json:"operation,omitempty"`
	// Kind defaults to the apiVersion and kind of the object, or of the old object.
	Kind gvk `json:"kind,omitzero"`
	// Object is the object in the request, and OldObject the one in storage, for UPDATE and
	// DELETE.
	Object    jsontext.Value `json:"object,omitempty"`
	OldObject jsontext.Value `json:"oldObject,omitempty"`
}

// admissionResult is the response of POST /api/admission.
type admissionResult struct {
	// Kind is the kind that was sent.
	Kind     gvk      `json:"kind"`
	Allowed  bool     `json:"allowed"`
	Warnings []string `json:"warnings,omitempty"`
	// Error is the StatusResult, in protobuf JSON.
	Error jsontext.Value `json:"error,omitempty"`
	// Object is the mutated object, when the plugin changed it.
	Object jsontext.Value `json:"object,omitempty"`
}

// defaultAdmission creates an object, as the API server asks before storing it.
const defaultAdmission = `{
  "operation": "CREATE",
  "object": {
    "apiVersion": "example.grafana.app/v1",
    "kind": "Example",
    "metadata": {"name": "example", "namespace": "default"},
    "spec": {}
  }
}`

func (s *Server) handleAdmission(w http.ResponseWriter, r *http.Request) {
	req := &pluginproto.AdmissionReviewRequest{}
	var kind gvk
	callWith(s, w, r, req,
		func(raw jsontext.Value) error {
			var in admissionRequest
			if err := json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)); err != nil {
				return err
			}
			var err error
			kind, err = in.build(req)
			return err
		},
		s.reviewAdmission,
		func(res *pluginproto.AdmissionReviewResponse, out *callResponse) error {
			result := admissionResult{Kind: kind, Allowed: res.GetAllowed(), Warnings: res.GetWarnings()}
			if len(res.GetObjectBytes()) > 0 {
				result.Object = rawJSON(res.GetObjectBytes())
			}
			var err error
			if result.Error, err = statusJSON(res.GetError()); err != nil {
				return err
			}
			out.Response, err = json.Marshal(result)
			return err
		})
}

// build fills in req from a, and returns the kind it sends.
func (a admissionRequest) build(req *pluginproto.AdmissionReviewRequest) (gvk, error) {
	switch strings.ToUpper(a.Operation) {
	case "", "CREATE":
		req.SetOperation(pluginproto.AdmissionReviewRequest_OPERATION_CREATE)
	case "UPDATE":
		req.SetOperation(pluginproto.AdmissionReviewRequest_OPERATION_UPDATE)
	case "DELETE":
		req.SetOperation(pluginproto.AdmissionReviewRequest_OPERATION_DELETE)
	default:
		return gvk{}, fmt.Errorf("operation %q: use CREATE, UPDATE or DELETE", a.Operation)
	}
	object, meta, err := readObject(a.Object)
	if err != nil {
		return gvk{}, fmt.Errorf("object: %w", err)
	}
	old, oldMeta, err := readObject(a.OldObject)
	if err != nil {
		return gvk{}, fmt.Errorf("oldObject: %w", err)
	}
	if object == nil && old == nil {
		return gvk{}, errors.New("send an object, or an oldObject")
	}
	kind := a.Kind
	if object != nil {
		kind = kind.fill(meta)
	} else {
		kind = kind.fill(oldMeta)
	}
	if kind.Group == "" || kind.Version == "" || kind.Kind == "" {
		return gvk{}, errors.New(`the kind needs a group, a version and a kind: set "kind", or the object's apiVersion and kind`)
	}
	req.SetKind(kind.proto())
	if object != nil {
		req.SetNamespace(meta.Metadata.Namespace)
	} else {
		req.SetNamespace(oldMeta.Metadata.Namespace)
	}
	req.SetObjectBytes(object)
	req.SetOldObjectBytes(old)
	return kind, nil
}

// conversionRequest is the request of POST /api/conversion.
type conversionRequest struct {
	// Target is the version to convert to. Its group and kind default to those of the first object.
	Target gvk `json:"target"`
	// Namespace defaults to the objects' namespace, if they all have the same one.
	Namespace string `json:"namespace,omitempty"`
	UID       string `json:"uid,omitempty"`
	// Objects are the objects to convert, each with its apiVersion and kind.
	Objects []jsontext.Value `json:"objects"`
}

// conversionResult is the response of POST /api/conversion.
type conversionResult struct {
	// Target and Namespace are the ones that were sent.
	Target    gvk    `json:"target"`
	Namespace string `json:"namespace,omitempty"`
	UID       string `json:"uid,omitempty"`
	// Error is the StatusResult, in protobuf JSON.
	Error     jsontext.Value    `json:"error,omitempty"`
	Converted []convertedObject `json:"converted,omitempty"`
}

type convertedObject struct {
	Object   jsontext.Value `json:"object"`
	Warnings []string       `json:"warnings,omitempty"`
}

// defaultConversion converts an object to v1, as the API server asks to serve it at v1.
const defaultConversion = `{
  "target": {"version": "v1"},
  "objects": [
    {
      "apiVersion": "example.grafana.app/v1alpha1",
      "kind": "Example",
      "metadata": {"name": "example", "namespace": "default"},
      "spec": {}
    }
  ]
}`

func (s *Server) handleConversion(w http.ResponseWriter, r *http.Request) {
	req := &pluginproto.ConvertObjectsRequest{}
	var sent conversionResult
	callWith(s, w, r, req,
		func(raw jsontext.Value) error {
			var in conversionRequest
			if err := json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)); err != nil {
				return err
			}
			var err error
			sent, err = in.build(req)
			return err
		},
		s.convertObjects,
		func(res *pluginproto.ConvertObjectsResponse, out *callResponse) error {
			result := sent
			result.UID = res.GetUid()
			for _, c := range res.GetConverted() {
				result.Converted = append(result.Converted, convertedObject{Object: rawJSON(c.GetRaw()), Warnings: c.GetWarnings()})
			}
			var err error
			if result.Error, err = statusJSON(res.GetError()); err != nil {
				return err
			}
			out.Response, err = json.Marshal(result)
			return err
		})
}

// build fills in req from c, and returns the target and namespace it sends.
func (c conversionRequest) build(req *pluginproto.ConvertObjectsRequest) (conversionResult, error) {
	if len(c.Objects) == 0 {
		return conversionResult{}, errors.New("send at least one object")
	}
	objects := make([][]byte, len(c.Objects))
	namespace := c.Namespace
	target := c.Target
	for i, raw := range c.Objects {
		object, meta, err := readObject(raw)
		if err != nil || object == nil {
			if err == nil {
				err = errors.New("must be a JSON object")
			}
			return conversionResult{}, fmt.Errorf("objects[%d]: %w", i, err)
		}
		if meta.APIVersion == "" || meta.Kind == "" {
			return conversionResult{}, fmt.Errorf("objects[%d]: the object needs an apiVersion and a kind, to convert from", i)
		}
		objects[i] = object
		if i == 0 {
			version := target.Version
			target = target.fill(meta)
			target.Version = version
			if c.Namespace == "" {
				namespace = meta.Metadata.Namespace
			}
		} else if c.Namespace == "" && namespace != meta.Metadata.Namespace {
			namespace = ""
		}
		source := (gvk{}).fill(meta)
		if source.Group != target.Group || source.Kind != target.Kind {
			return conversionResult{}, fmt.Errorf("objects[%d]: conversion requires the target group and kind %s/%s", i, target.Group, target.Kind)
		}
	}
	if target.Version == "" || target.Group == "" || target.Kind == "" {
		return conversionResult{}, errors.New(`the target needs a version, and a group and kind from it or the first object`)
	}
	req.SetTarget(target.proto())
	req.SetNamespace(namespace)
	req.SetUid(c.UID)
	req.SetObjects(objects)
	return conversionResult{Target: target, Namespace: namespace}, nil
}

type admissionBackend struct {
	pluginproto.AdmissionServiceClient
}

func (b admissionBackend) AdmissionReview(ctx context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	return b.AdmissionServiceClient.AdmissionReview(ctx, req)
}

// Preserve raw RPC testing for requests without a matching declaration.
func (s *Server) reviewAdmission(ctx context.Context, req *pluginproto.AdmissionReviewRequest, opts ...grpc.CallOption) (*pluginproto.AdmissionReviewResponse, error) {
	group, err := s.readGroup(req.GetKind().GetGroup())
	if err != nil {
		return nil, err
	}
	if group != nil {
		h := group.Kinds[req.GetKind().GetKind()].Hooks
		if h.Mutation != nil || len(h.Validation) > 0 {
			if group.admissionErr != nil {
				return nil, group.admissionErr
			}
			return group.reviewer.AdmissionReview(ctx, req)
		}
	}
	return s.admission.AdmissionReview(ctx, req, opts...)
}

func (s *Server) convertObjects(ctx context.Context, req *pluginproto.ConvertObjectsRequest, opts ...grpc.CallOption) (*pluginproto.ConvertObjectsResponse, error) {
	target := req.GetTarget()
	group, err := s.readGroup(target.GetGroup())
	if err != nil {
		return nil, err
	}
	if group != nil && len(group.Kinds[target.GetKind()].Hooks.Conversions) > 0 {
		return group.convert(ctx, req)
	}
	return s.conversion.ConvertObjects(ctx, req, opts...)
}

func (g *loadedGroup) convert(ctx context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	if g.conversionErr != nil {
		return nil, g.conversionErr
	}
	return g.converter.ConvertObjects(ctx, req)
}
