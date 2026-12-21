// Package v1alpha1 defines the KindDefinition response for discovery queries.
package v1alpha1

import (
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	pluginapi "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// KindDefinition describes a kind declared by a plugin.
type KindDefinition struct {
	metav1.TypeMeta `json:",inline"`
	Spec            Spec `json:"spec"`
}

// Spec carries the identity that comes from the enclosing manifest when inline.
type Spec struct {
	Plugin string `json:"plugin"`
	Group  string `json:"group"`
	Kind   string `json:"kind"`
	Fields `json:",inline"`
}

// Fields shares the inline definition's fields without its strict JSON decoder.
// The decoder for an inline kind would reject the three identifying fields.
type Fields pluginapi.KindDefinition

// New builds a discovery response for one kind without sharing data with m.
func New(m manifest.PluginManifest, group, kind string) (*KindDefinition, error) {
	for _, api := range m.APIs {
		if api.Group != group {
			continue
		}
		def, ok := api.Kinds[kind]
		if !ok {
			break
		}
		// Copy only the requested kind, including its schemas and hooks.
		selected := manifest.GroupDefinition{Group: group, Kinds: map[string]manifest.KindDefinition{kind: def}}
		wire, err := manifestutil.GroupSpec(selected)
		if err != nil {
			return nil, err
		}
		return &KindDefinition{
			APIVersion: pluginapi.GroupVersion.String(),
			Kind:       "KindDefinition",
			Spec:       Spec{Plugin: m.ID, Group: group, Kind: kind, Fields: Fields(wire.Kinds[kind])},
		}, nil
	}
	return nil, fmt.Errorf("plugin %q does not declare %s in group %q", m.ID, kind, group)
}
