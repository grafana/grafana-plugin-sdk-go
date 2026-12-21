package v1alpha1

import (
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// KindDefinition describes a kind declared by a plugin.
type KindDefinition struct {
	metav1.TypeMeta `json:",inline"`
	Spec            KindDefinitionSpec `json:"spec"`
}

// KindDefinitionSpec carries the identity that comes from the enclosing manifest when inline.
type KindDefinitionSpec struct {
	Plugin               string `json:"plugin"`
	Group                string `json:"group"`
	Kind                 string `json:"kind"`
	KindDefinitionFields `json:",inline"`
}

// KindDefinitionFields shares the inline definition's fields without its strict JSON decoder.
// The decoder for an inline kind would reject the three identifying fields.
type KindDefinitionFields PluginManifestKindDefinition

// NewKindDefinition builds a discovery response for one kind without sharing data with m.
func NewKindDefinition(m manifest.PluginManifest, group, kind string) (*KindDefinition, error) {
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
		wire, err := GroupDefinitionFromManifest(selected.DeepCopy())
		if err != nil {
			return nil, err
		}
		return &KindDefinition{
			APIVersion: GroupVersion.String(),
			Kind:       "KindDefinition",
			Spec:       KindDefinitionSpec{Plugin: m.ID, Group: group, Kind: kind, KindDefinitionFields: KindDefinitionFields(wire.Kinds[kind])},
		}, nil
	}
	return nil, fmt.Errorf("plugin %q does not declare %s in group %q", m.ID, kind, group)
}
