// Package pluginjson reads legacy plugin definitions for manifest conversion.
package pluginjson

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// Plugin contains the identity and capabilities used to describe a plugin's API.
// Other fields, including UI metadata and role declarations, are retained as JSON for
// conversion without losing number precision or plugin-specific declarations.
type Plugin struct {
	ID          string                    `json:"id"`
	Type        string                    `json:"type"`
	Name        string                    `json:"name"`
	Info        Info                      `json:"info"`
	Backend     bool                      `json:"backend"`
	Executable  string                    `json:"executable"`
	AutoEnabled bool                      `json:"autoEnabled"`
	Metrics     bool                      `json:"metrics"`
	Logs        bool                      `json:"logs"`
	Tracing     bool                      `json:"tracing"`
	Alerting    bool                      `json:"alerting"`
	Streaming   bool                      `json:"streaming"`
	Annotations bool                      `json:"annotations"`
	Routes      []*Route                  `json:"routes"`
	IAM         *IAM                      `json:"iam,omitempty"`
	Fields      map[string]jsontext.Value `json:"-"`
}

// Info contains release metadata used by the plugin manifest.
type Info struct {
	Version     string `json:"version"`
	Description string `json:"description"`
}

// IAM declares permissions requested for the plugin's service account.
type IAM struct {
	Permissions []Permission `json:"permissions,omitempty"`
}

// Permission is a legacy Grafana action and scope. Conversion to manifest kind
// permissions requires mapping these to API groups, resources and actions.
type Permission struct {
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// Route adds the legacy path and method to the proxy declaration used by manifests.
// Parsing preserves templates and method lists; conversion decides how to map
// them to OpenAPI operations.
type Route struct {
	Path   string `json:"path"`
	Method string `json:"method"`
	routes.ProxyTarget
	Fields map[string]jsontext.Value `json:"-"`
}

// UnmarshalJSON retains every original field alongside the typed values.
func (p *Plugin) UnmarshalJSON(data []byte) error {
	type plain Plugin
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if err := json.Unmarshal(data, &decoded.Fields); err != nil {
		return err
	}
	*p = Plugin(decoded)
	return nil
}

// UnmarshalJSON retains route fields that a future converter may need.
func (r *Route) UnmarshalJSON(data []byte) error {
	type plain Route
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if err := json.Unmarshal(data, &decoded.Fields); err != nil {
		return err
	}
	*r = Route(decoded)
	return nil
}

// Read reads one plugin.json object. It checks the plugin identity, but does not
// apply Grafana server defaults or validate a generated manifest.
func Read(r io.Reader) (*Plugin, error) {
	var plugin *Plugin
	if err := json.UnmarshalRead(r, &plugin); err != nil {
		return nil, fmt.Errorf("read plugin.json: %w", err)
	}
	if plugin == nil || plugin.ID == "" {
		return nil, errors.New("plugin.json: id is required")
	}
	switch plugin.Type {
	case "app", "datasource", "panel", "renderer":
	default:
		return nil, fmt.Errorf("plugin.json: invalid type %q", plugin.Type)
	}
	return plugin, nil
}

// ReadFile reads a plugin.json at filename.
func ReadFile(filename string) (*Plugin, error) {
	f, err := os.Open(filename) // #nosec G304 -- the caller selects the plugin definition.
	if err != nil {
		return nil, fmt.Errorf("read plugin.json %q: %w", filename, err)
	}
	defer func() { _ = f.Close() }()
	plugin, err := Read(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	return plugin, nil
}
