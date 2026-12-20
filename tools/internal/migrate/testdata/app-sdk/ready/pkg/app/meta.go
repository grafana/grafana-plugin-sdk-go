package app

import "github.com/grafana/grafana-app-sdk/resource"

// Path reads the metadata through a variable, which the rewrite replaces with reads of obj.
func Path(obj resource.Object) string {
	meta := obj.GetStaticMetadata()
	return meta.Namespace + "/" + meta.Name
}

type request struct{ Object resource.Object }

// RequestName reads the metadata of an object in a field.
func RequestName(req *request) string {
	meta := req.Object.GetStaticMetadata()
	return meta.Name
}

// Resource reads the kind's resource name, which v3 calls Resource rather than Plural.
func Resource(kind resource.Kind) string {
	return "/" + kind.Plural()
}

// Swap reads the metadata after obj changes: the variable stays.
func Swap(obj, other resource.Object) string {
	meta := obj.GetStaticMetadata()
	obj = other
	return meta.Name + obj.GetStaticMetadata().Name
}

// Whole uses the metadata itself: the variable stays.
func Whole(obj resource.Object) resource.Identifier {
	meta := obj.GetStaticMetadata()
	return meta.Identifier()
}

// Later reads the metadata in a function literal: the variable stays.
func Later(obj resource.Object) func() string {
	meta := obj.GetStaticMetadata()
	return func() string { return meta.Name }
}
