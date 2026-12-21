// Package admission compiles kind hooks for Grafana and plugin tests.
package admission

import (
	"fmt"
	"slices"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/hookscript"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// Reviewer holds a compiled group revision. Calls may run concurrently.
type Reviewer struct {
	group   string
	plans   map[key]plan
	backend pluginproto.AdmissionServiceServer
}

type key struct {
	kind, version string
	op            pluginproto.AdmissionReviewRequest_Operation
}

type plan struct {
	operation        manifest.AdmissionOperation
	mutation         *handler
	validation       []*handler
	pluginValidation bool
}

type handler struct {
	index          int
	field, message string
	run            hookscript.Program // nil selects the plugin
}

// New compiles every handler, including overridden defaults. A nil backend
// is valid until a request selects a plugin handler. A shared backend must
// support concurrent calls.
func New(group manifest.GroupDefinition, backend pluginproto.AdmissionServiceServer) (*Reviewer, error) {
	if err := group.Validate(); err != nil {
		return nil, err
	}
	r := &Reviewer{group: group.Group, plans: make(map[key]plan), backend: backend}
	operations := map[pluginproto.AdmissionReviewRequest_Operation]manifest.AdmissionOperation{
		pluginproto.AdmissionReviewRequest_OPERATION_CREATE: manifest.AdmissionOperationCreate,
		pluginproto.AdmissionReviewRequest_OPERATION_UPDATE: manifest.AdmissionOperationUpdate,
		pluginproto.AdmissionReviewRequest_OPERATION_DELETE: manifest.AdmissionOperationDelete,
	}
	for name, kind := range group.Kinds {
		for version := range kind.Versions {
			for op, operation := range operations {
				r.plans[key{name, version, op}] = plan{operation: operation}
			}
		}
		if m := kind.Hooks.Mutation; m != nil {
			if err := r.add(name, *m, -1); err != nil {
				return nil, fmt.Errorf("admission %s mutation: %w", name, err)
			}
		}
		for i, rule := range kind.Hooks.Validation {
			if err := r.add(name, rule, i); err != nil {
				return nil, fmt.Errorf("admission %s validation[%d]: %w", name, i, err)
			}
		}
	}
	return r, nil
}

// Compile once per declaration and share it across matching versions and operations.
func (r *Reviewer) add(kind string, rule manifest.AdmissionHook, index int) error {
	compiled := map[string]*handler{}
	add := func(version string, h manifest.HookHandler) error {
		handler, err := compileHandler(h, index < 0)
		if err != nil {
			return err
		}
		handler.index = index
		compiled[version] = handler
		return nil
	}
	if rule.Default != nil {
		if err := add("", *rule.Default); err != nil {
			return fmt.Errorf("default: %w", err)
		}
	}
	for version, h := range rule.Versions {
		if err := add(version, h); err != nil {
			return fmt.Errorf("%s: %w", version, err)
		}
	}
	for key, p := range r.plans {
		if key.kind != kind || (!slices.Contains(rule.Operations, p.operation) && !slices.Contains(rule.Operations, manifest.AdmissionOperationAny)) {
			continue
		}
		h := compiled[key.version]
		if h == nil {
			h = compiled[""]
		}
		switch {
		case h == nil:
			continue
		case index < 0:
			p.mutation = h
		case h.run == nil:
			p.pluginValidation = true
		default:
			p.validation = append(p.validation, h)
		}
		r.plans[key] = p
	}
	return nil
}

func compileHandler(h manifest.HookHandler, mutation bool) (*handler, error) {
	out := &handler{field: h.Field, message: h.Message}
	var err error
	switch h.Engine {
	case "plugin":
	case "risor":
		phase := hookscript.Validation
		if mutation {
			phase = hookscript.Mutation
		}
		out.run, err = hookscript.Compile(h.Script, phase)
	default:
		return nil, fmt.Errorf("unknown engine %q", h.Engine)
	}
	return out, err
}
