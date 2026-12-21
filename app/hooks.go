package app

import (
	"fmt"
	"slices"
	"strings"
)

// KindHooks declares the admission and conversion handlers for one kind.
type KindHooks struct {
	Mutation    *AdmissionHook     `json:"mutation,omitempty" yaml:"mutation,omitempty"`
	Validation  []AdmissionHook    `json:"validation,omitempty" yaml:"validation,omitempty"`
	Conversions []ObjectConversion `json:"conversions,omitempty" yaml:"conversions,omitempty"`
}

// IsZero reports whether the kind declares no hooks.
func (h KindHooks) IsZero() bool {
	return h.Mutation == nil && len(h.Validation) == 0 && len(h.Conversions) == 0
}

// Declarative reports whether every hook can run without a plugin callback.
// Empty hooks are declarative. A plugin callback anywhere in the rules requires a backend.
func (h KindHooks) Declarative() bool {
	if h.Mutation != nil && h.Mutation.usesPlugin() || slices.ContainsFunc(h.Validation, AdmissionHook.usesPlugin) {
		return false
	}
	return !slices.ContainsFunc(h.Conversions, func(rule ObjectConversion) bool { return rule.Engine == "plugin" })
}

// AdmissionHook selects one handler for an operation and resource version.
type AdmissionHook struct {
	Operations []AdmissionOperation   `json:"operations" yaml:"operations"`
	Default    *HookHandler           `json:"default,omitempty" yaml:"default,omitempty"`
	Versions   map[string]HookHandler `json:"versions,omitempty" yaml:"versions,omitempty"`
}

// HookHandler describes a local script or a plugin callback. Field and Message
// identify the cause when a script denies the request.
type HookHandler struct {
	Engine      string `json:"engine" yaml:"engine"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Script      string `json:"script,omitempty" yaml:"script,omitempty"`
	Field       string `json:"field,omitempty" yaml:"field,omitempty"`
	Message     string `json:"message,omitempty" yaml:"message,omitempty"`
}

// Handler selects the exact version first. An absent default skips unmatched versions.
func (h AdmissionHook) Handler(version string) (HookHandler, bool) {
	if rule, ok := h.Versions[version]; ok {
		return rule, true
	}
	if h.Default != nil {
		return *h.Default, true
	}
	return HookHandler{}, false
}

func (h AdmissionHook) usesPlugin() bool {
	if h.Default != nil && h.Default.Engine == "plugin" {
		return true
	}
	for _, handler := range h.Versions {
		if handler.Engine == "plugin" {
			return true
		}
	}
	return false
}

func (h KindHooks) validateAdmission(versions map[string]bool) error {
	if h.Mutation != nil {
		if err := h.Mutation.validate(versions); err != nil {
			return fmt.Errorf("mutation: %w", err)
		}
	}
	callbacks := map[string]map[AdmissionOperation]bool{}
	for i, rule := range h.Validation {
		if err := rule.validate(versions); err != nil {
			return fmt.Errorf("validation[%d]: %w", i, err)
		}
		for version := range versions {
			handler, ok := rule.Handler(version)
			if !ok || handler.Engine != "plugin" {
				continue
			}
			ops := callbacks[version]
			if ops == nil {
				ops = map[AdmissionOperation]bool{}
				callbacks[version] = ops
			}
			for _, op := range rule.Operations {
				if ops[op] || ops[AdmissionOperationAny] || op == AdmissionOperationAny && len(ops) > 0 {
					return fmt.Errorf("overlapping plugin validation rules for %s %s", version, op)
				}
				ops[op] = true
			}
		}
	}
	return nil
}

func (h AdmissionHook) validate(versions map[string]bool) error {
	if len(h.Operations) == 0 {
		return fmt.Errorf("operations are required")
	}
	for i, op := range h.Operations {
		switch op {
		case AdmissionOperationAny:
			if len(h.Operations) > 1 {
				return fmt.Errorf("cannot combine * with named operations")
			}
		case AdmissionOperationCreate, AdmissionOperationUpdate, AdmissionOperationDelete, AdmissionOperationConnect:
		default:
			return fmt.Errorf("invalid operation %q", op)
		}
		if slices.Contains(h.Operations[:i], op) {
			return fmt.Errorf("duplicate operation %q", op)
		}
	}
	if h.Default == nil && len(h.Versions) == 0 {
		return fmt.Errorf("default or versions is required")
	}
	if h.Default != nil {
		if err := h.Default.validate(); err != nil {
			return fmt.Errorf("default: %w", err)
		}
	}
	for v, handler := range h.Versions {
		if !versions[v] {
			return fmt.Errorf("unknown version %q", v)
		}
		if err := handler.validate(); err != nil {
			return fmt.Errorf("%s: %w", v, err)
		}
	}
	return nil
}

func (h HookHandler) validate() error {
	switch h.Engine {
	case "plugin":
		if h.Script != "" || h.Message != "" || h.Field != "" {
			return fmt.Errorf("plugin handler forbids script, message and field")
		}
	case "risor":
		if strings.TrimSpace(h.Script) == "" {
			return fmt.Errorf("%s requires a script", h.Engine)
		}
	default:
		return fmt.Errorf("unsupported engine %q", h.Engine)
	}
	return nil
}
