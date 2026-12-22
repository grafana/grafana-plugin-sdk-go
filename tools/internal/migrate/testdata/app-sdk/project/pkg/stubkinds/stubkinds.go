// Package stubkinds builds kinds by hand to list APIs without generated code.
package stubkinds

import (
	"io"

	"github.com/grafana/grafana-app-sdk/plugin"
	"github.com/grafana/grafana-app-sdk/resource"
)

// Stub is a namespaced kind with an item codec of its own, which v3 no longer calls.
func Stub(group, version, kind, plural string) resource.Kind {
	return resource.Kind{
		Schema: resource.NewSimpleSchema(group, version, &resource.UntypedObject{}, &resource.UntypedList{},
			resource.WithKind(kind),
			resource.WithPlural(plural),
			resource.WithScope(resource.NamespacedScope),
		),
		Codecs: map[resource.KindEncoding]resource.Codec{
			resource.KindEncodingJSON: countCodec{resource.NewJSONCodec()},
		},
	}
}

// GadgetKind is cluster-scoped, and NewSimpleSchema names it and its resource.
var GadgetKind = resource.Kind{Schema: resource.NewSimpleSchema("gadget.example.app", "v1", &Gadget{}, new(GadgetList), resource.WithScope(resource.ClusterScope)), Codecs: map[resource.KindEncoding]resource.Codec{resource.KindEncodingJSON: resource.NewJSONCodec()}}

// SelectableKind sets selectable fields, which v3's Kind types differently, so it stays marked.
var SelectableKind = resource.Kind{
	Schema: resource.NewSimpleSchema("gadget.example.app", "v1", &Gadget{}, &GadgetList{},
		resource.WithSelectableFields([]resource.SelectableField{{FieldSelector: "spec.name"}})),
}

// Gadget is an object.
type Gadget struct{ resource.UntypedObject }

// GadgetList is a list of gadgets.
type GadgetList struct{ resource.UntypedList }

// countCodec reads an item without decoding it.
type countCodec struct{ resource.Codec }

// Read reads nothing.
func (countCodec) Read(io.Reader, resource.Object) error { return nil }

// List builds a client for a stub kind. Its tests give it a generator from a helper, which
// becomes a registry helper, so it takes a registry.
func List(gen resource.ClientGenerator) (resource.Client, error) {
	return gen.ClientFor(Stub("gadget.example.app", "v1", "Gadget", "gadgets"))
}

// Escape hands its generator to app-sdk, so it keeps taking one.
func Escape(gen resource.ClientGenerator) plugin.Option {
	return plugin.WithClientGenerator(gen)
}
