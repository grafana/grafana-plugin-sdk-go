package admission

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/hookscript"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

var _ pluginproto.AdmissionServiceServer = (*Reviewer)(nil)

// AdmissionReview runs mutation before validation. A denial is a response
// with Allowed false. An error means evaluation could not complete.
func (r *Reviewer) AdmissionReview(ctx context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	k := req.GetKind()
	p, ok := r.plans[key{k.GetKind(), k.GetVersion(), req.GetOperation()}]
	if !ok || k.GetGroup() != r.group {
		return nil, fmt.Errorf("unknown admission target %s/%s %s %s", k.GetGroup(), k.GetVersion(), k.GetKind(), req.GetOperation())
	}
	mutation, local, callback := p.mutation, p.validation, p.pluginValidation
	rsp := pluginproto.AdmissionReviewResponse_builder{Allowed: new(true)}.Build()
	if mutation == nil && len(local) == 0 {
		if callback {
			return r.call(ctx, req, false)
		}
		return rsp, nil
	}
	// The single plugin RPC covers both phases if both select the backend.
	if mutation != nil && mutation.run == nil {
		var err error
		rsp, err = r.call(ctx, req, true)
		if err != nil || !rsp.GetAllowed() || rsp.GetError() != nil || len(local) == 0 {
			return rsp, err
		}
		callback = false
	}
	vars, err := inputs(req, p.operation)
	if err != nil {
		return nil, err
	}
	if mutation != nil {
		if err := applyMutation(ctx, mutation, vars, req, rsp); err != nil {
			return nil, err
		}
		if !rsp.GetAllowed() {
			return rsp, nil
		}
	}
	if err := validate(ctx, local, vars, rsp); err != nil {
		return nil, err
	}
	if !rsp.GetAllowed() {
		return rsp, nil
	}
	if callback {
		next := req
		if len(rsp.GetObjectBytes()) > 0 {
			next = proto.CloneOf(req)
			next.SetObjectBytes(rsp.GetObjectBytes())
		}
		result, err := r.call(ctx, next, false)
		if err != nil || !result.GetAllowed() || result.GetError() != nil {
			return result, err
		}
		rsp.SetWarnings(result.GetWarnings())
	}
	return rsp, nil
}

func (r *Reviewer) call(ctx context.Context, req *pluginproto.AdmissionReviewRequest, mutation bool) (*pluginproto.AdmissionReviewResponse, error) {
	if r.backend == nil {
		return nil, errors.New("admission requires a plugin backend")
	}
	rsp, err := r.backend.AdmissionReview(ctx, req)
	if err != nil {
		return nil, err
	}
	if rsp == nil {
		return nil, errors.New("plugin returned no admission response")
	}
	if len(rsp.GetObjectBytes()) > 0 && (!mutation || req.GetOperation() == pluginproto.AdmissionReviewRequest_OPERATION_DELETE || !rsp.GetAllowed() || rsp.GetError() != nil) {
		return nil, errors.New("only an allowed mutation may return an object")
	}
	return rsp, nil
}

func inputs(req *pluginproto.AdmissionReviewRequest, op manifest.AdmissionOperation) (map[string]any, error) {
	k := req.GetKind()
	vars := map[string]any{"operation": string(op), "version": k.GetVersion()}
	for name, raw := range map[string][]byte{"object": req.GetObjectBytes(), "oldObject": req.GetOldObjectBytes()} {
		var obj map[string]any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &obj, hookscript.Numbers); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			if obj == nil || obj["apiVersion"] != k.GetGroup()+"/"+k.GetVersion() || obj["kind"] != k.GetKind() {
				return nil, fmt.Errorf("%s does not match request kind", name)
			}
		} else if (name == "object" && op != manifest.AdmissionOperationDelete) || (name == "oldObject" && op != manifest.AdmissionOperationCreate) {
			return nil, fmt.Errorf("%s requires %s", op, name)
		}
		vars[name] = obj
	}
	return vars, nil
}

func applyMutation(ctx context.Context, h *handler, vars map[string]any, req *pluginproto.AdmissionReviewRequest, rsp *pluginproto.AdmissionReviewResponse) error {
	var obj map[string]any
	if h.run == nil {
		if len(rsp.GetObjectBytes()) == 0 {
			return nil
		}
		if err := json.Unmarshal(rsp.GetObjectBytes(), &obj, hookscript.Numbers); err != nil {
			return err
		}
	} else {
		result, err := h.run(ctx, vars)
		if err != nil {
			return fmt.Errorf("mutation: %w", err)
		}
		if allowed, ok := result.(bool); ok {
			if !allowed {
				deny(rsp, []*pluginproto.StatusCause{h.cause()})
			}
			return nil
		}
		obj, _ = result.(map[string]any)
	}
	if obj == nil || req.GetOperation() == pluginproto.AdmissionReviewRequest_OPERATION_DELETE {
		return errors.New("invalid mutation result")
	}
	original, _ := vars["object"].(map[string]any)
	if err := restoreIdentity(obj, original); err != nil {
		return err
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	rsp.SetObjectBytes(raw)
	vars["object"] = obj
	return nil
}

// Keep the same identity fields as Grafana's kind store before validation.
func restoreIdentity(obj, original map[string]any) error {
	obj["apiVersion"], obj["kind"] = original["apiVersion"], original["kind"]
	before, _ := original["metadata"].(map[string]any)
	meta, ok := obj["metadata"].(map[string]any)
	if !ok {
		if obj["metadata"] != nil {
			return errors.New("mutation metadata must be an object")
		}
		meta = map[string]any{}
		obj["metadata"] = meta
	}
	for _, key := range []string{"name", "generateName", "namespace", "uid", "resourceVersion", "managedFields"} {
		if v, ok := before[key]; ok {
			meta[key] = v
		} else {
			delete(meta, key)
		}
	}
	return nil
}

func validate(ctx context.Context, rules []*handler, vars map[string]any, rsp *pluginproto.AdmissionReviewResponse) error {
	var causes []*pluginproto.StatusCause
	for _, h := range rules {
		value, err := h.run(ctx, vars)
		if err != nil {
			return fmt.Errorf("validation[%d]: %w", h.index, err)
		}
		allowed, ok := value.(bool)
		if !ok {
			return fmt.Errorf("validation[%d] must return bool", h.index)
		}
		if !allowed {
			causes = append(causes, h.cause())
		}
	}
	if len(causes) > 0 {
		deny(rsp, causes)
	}
	return nil
}

func (h *handler) cause() *pluginproto.StatusCause {
	msg := h.message
	if msg == "" {
		msg = "Admission rule failed"
	}
	cause := pluginproto.StatusCause_builder{Message: &msg}.Build()
	if h.field != "" {
		cause.SetField(h.field)
		cause.SetReason("FieldValueInvalid")
	}
	return cause
}

func deny(rsp *pluginproto.AdmissionReviewResponse, causes []*pluginproto.StatusCause) {
	messages := make([]string, len(causes))
	for i, c := range causes {
		messages[i] = c.GetMessage()
	}
	rsp.SetAllowed(false)
	rsp.ClearObjectBytes()
	rsp.SetError(pluginproto.StatusResult_builder{
		Status: new("Failure"), Reason: new("Invalid"), Code: new(int32(422)), Message: new(strings.Join(messages, "; ")),
		Details: pluginproto.StatusDetails_builder{Causes: causes}.Build(),
	}.Build())
}
