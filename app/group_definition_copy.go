package app

import (
	"reflect"

	"k8s.io/kube-openapi/pkg/validation/spec"
)

// DeepCopy copies the manifest, including its JSON-compatible schemas and extension values.
func (m GroupDefinition) DeepCopy() GroupDefinition {
	return copyManifestValue(reflect.ValueOf(m)).Interface().(GroupDefinition)
}

var (
	versionSchemaType = reflect.TypeFor[VersionSchema]()
	openAPIRefType    = reflect.TypeFor[spec.Ref]()
)

func copyManifestValue(src reflect.Value) reflect.Value {
	if src.Type() == versionSchemaType {
		schema := src.Interface().(VersionSchema)
		if schema.raw != nil {
			schema.raw = copyManifestValue(reflect.ValueOf(schema.raw)).Interface().(map[string]any)
		}
		return reflect.ValueOf(schema)
	}
	if src.Type() == openAPIRefType {
		ref := src.Interface().(spec.Ref)
		return reflect.ValueOf(spec.MustCreateRef(ref.String()))
	}
	dst := reflect.New(src.Type()).Elem()
	switch src.Kind() {
	case reflect.Pointer:
		if !src.IsNil() {
			dst.Set(reflect.New(src.Type().Elem()))
			dst.Elem().Set(copyManifestValue(src.Elem()))
		}
	case reflect.Interface:
		if !src.IsNil() {
			dst.Set(copyManifestValue(src.Elem()))
		}
	case reflect.Map:
		if !src.IsNil() {
			dst.Set(reflect.MakeMapWithSize(src.Type(), src.Len()))
			iter := src.MapRange()
			for iter.Next() {
				dst.SetMapIndex(iter.Key(), copyManifestValue(iter.Value()))
			}
		}
	case reflect.Slice:
		if !src.IsNil() {
			dst.Set(reflect.MakeSlice(src.Type(), src.Len(), src.Len()))
			for i := 0; i < src.Len(); i++ {
				dst.Index(i).Set(copyManifestValue(src.Index(i)))
			}
		}
	case reflect.Array:
		for i := 0; i < src.Len(); i++ {
			dst.Index(i).Set(copyManifestValue(src.Index(i)))
		}
	case reflect.Struct:
		// Preserve opaque value state (for example time.Time); recurse through public data.
		dst.Set(src)
		for i := 0; i < src.NumField(); i++ {
			if src.Type().Field(i).IsExported() {
				dst.Field(i).Set(copyManifestValue(src.Field(i)))
			}
		}
	default:
		dst.Set(src)
	}
	return dst
}
