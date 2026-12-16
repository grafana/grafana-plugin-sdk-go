// Adapted from Grafana's pkg/apimachinery/utils (meta.go, manager.go).

package resource

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Annotation keys Grafana stores object metadata under.
const (
	AnnoKeyCreatedBy        = "grafana.app/createdBy"
	AnnoKeyUpdatedTimestamp = "grafana.app/updatedTimestamp"
	AnnoKeyUpdatedBy        = "grafana.app/updatedBy"
	AnnoKeyFolder           = "grafana.app/folder"
	AnnoKeyMessage          = "grafana.app/message"
)

// Annotations used to store manager properties. A resource only counts as managed
// when AnnoKeyManagerIdentity is non-empty, except for the classic shim kinds.
const (
	AnnoKeyManagerKind        = "grafana.app/managedBy"
	AnnoKeyManagerIdentity    = "grafana.app/managerId"
	AnnoKeyManagerAllowsEdits = "grafana.app/managerAllowsEdits"
	AnnoKeyManagerSuspended   = "grafana.app/managerSuspended"
)

// Annotations used to store source properties. Only managers that reconcile from a
// source set these; Terraform and kubectl have no source.
const (
	AnnoKeySourcePath      = "grafana.app/sourcePath"
	AnnoKeySourceChecksum  = "grafana.app/sourceChecksum"
	AnnoKeySourceTimestamp = "grafana.app/sourceTimestamp"
)

// Older keys, still read when the current key is absent.
const (
	// Written by grafana-app-sdk and earlier versions of this SDK.
	oldAnnoKeyCreatedBy       = "grafana.com/createdBy"
	oldAnnoKeyUpdatedBy       = "grafana.com/updatedBy"
	oldAnnoKeyUpdateTimestamp = "grafana.com/updateTimestamp"

	// Predecessors of the manager and source annotations.
	oldAnnoKeyRepoName      = "grafana.app/repoName"
	oldAnnoKeyRepoPath      = "grafana.app/repoPath"
	oldAnnoKeyRepoHash      = "grafana.app/repoHash"
	oldAnnoKeyRepoTimestamp = "grafana.app/repoTimestamp"
)

// subresourceStatus is the name of the status subresource.
const subresourceStatus = "status"

// Object is the view of an API object that Accessor returns. It reads and writes the
// Kubernetes object metadata, the grafana.app/ annotations, and the spec, status and
// other subresources.
type Object interface {
	metav1.Object

	GetGroupVersionKind() schema.GroupVersionKind
	// GetRuntimeObject returns the object passed to Accessor, if it is a runtime.Object.
	GetRuntimeObject() (runtime.Object, bool)

	GetAnnotation(key string) string
	// SetAnnotation sets an annotation. An empty value removes it.
	SetAnnotation(key, val string)

	GetCreatedBy() string
	SetCreatedBy(user string)
	GetUpdatedBy() string
	SetUpdatedBy(user string)
	// GetUpdatedTimestamp returns nil when the object has no update timestamp.
	GetUpdatedTimestamp() (*time.Time, error)
	SetUpdatedTimestamp(v *time.Time)
	SetUpdatedTimestampMillis(unix int64)
	GetFolder() string
	SetFolder(uid string)
	GetMessage() string
	SetMessage(msg string)

	GetSpec() (any, error)
	SetSpec(any) error
	GetStatus() (any, error)
	// SetStatus sets the status. The type must match the existing value.
	SetStatus(any) error

	// GetSubresources returns the object's subresources, such as status, by name.
	GetSubresources() map[string]any
	// GetSubresource returns the named subresource. The second value is false
	// if the object has no such subresource.
	GetSubresource(name string) (any, bool)
	// SetSubresource sets the named subresource. The type must match the existing value.
	SetSubresource(name string, val any) error

	// FindTitle looks for spec.title, spec.name and title, in that order,
	// and returns defaultTitle if none is set.
	FindTitle(defaultTitle string) string

	// GetManagerProperties returns the tool that manages the object.
	// The second value is false when the object is not managed.
	GetManagerProperties() (ManagerProperties, bool)
	SetManagerProperties(ManagerProperties)

	// GetSourceProperties returns where a managed object was read from.
	// The second value is false when no source property is set.
	GetSourceProperties() (SourceProperties, bool)
	SetSourceProperties(SourceProperties)

	// GetSecureValues reads the object's secure values.
	GetSecureValues() (InlineSecureValues, error)
	// SetSecureValues writes the object's secure values. On writes they may hold
	// inline secrets; on reads they hold only references.
	SetSecureValues(InlineSecureValues) error
}

// specObject is implemented by typed objects, including the generated kinds,
// that give access to their spec without reflection.
type specObject interface {
	GetSpec() any
	SetSpec(any) error
}

// subresourceObject is implemented by typed objects, including the generated kinds,
// that give access to their subresources without reflection.
type subresourceObject interface {
	GetSubresources() map[string]any
	GetSubresource(name string) (any, bool)
	SetSubresource(name string, val any) error
}

// Accessor returns an Object for obj, which must be a pointer to an API object that
// implements metav1.Object, like k8s.io/apimachinery/pkg/api/meta.Accessor.
// Typed objects with GetSpec, SetSpec and the subresource methods, as the generated
// kinds have, are read through those methods. Other objects, such as
// *unstructured.Unstructured, native Kubernetes types and the objects inside
// UnstructuredWrapper and WrappedObject, are read through their Spec and Status
// fields or map keys.
func Accessor(obj any) (Object, error) {
	if obj == nil {
		return nil, fmt.Errorf("unable to read metadata from nil object")
	}
	if a, ok := obj.(*accessor); ok {
		return a, nil
	}
	o, err := meta.Accessor(obj)
	if err != nil {
		return nil, fmt.Errorf("unable to read metadata from %T: %w", obj, err)
	}
	a := &accessor{Object: o, raw: obj, inner: obj}
	if w, ok := obj.(interface{ UnwrapObject() runtime.Object }); ok && w.UnwrapObject() != nil {
		a.inner = w.UnwrapObject()
	}
	a.spec, _ = a.inner.(specObject)
	a.subresources, _ = a.inner.(subresourceObject)
	a.r = reflect.ValueOf(a.inner)
	if a.r.Kind() == reflect.Pointer || a.r.Kind() == reflect.Interface {
		a.r = a.r.Elem()
	}
	return a, nil
}

var _ Object = (*accessor)(nil)

type accessor struct {
	metav1.Object

	raw          any               // the object passed to Accessor
	inner        any               // raw, or the object a wrapper holds
	spec         specObject        // inner, if it has spec methods
	subresources subresourceObject // inner, if it has subresource methods
	r            reflect.Value     // inner, dereferenced
}

func (m *accessor) asUnstructured() (*unstructured.Unstructured, bool) {
	u, ok := m.inner.(*unstructured.Unstructured)
	return u, ok && u != nil
}

func (m *accessor) GetRuntimeObject() (runtime.Object, bool) {
	obj, ok := m.raw.(runtime.Object)
	return obj, ok
}

func (m *accessor) GetGroupVersionKind() schema.GroupVersionKind {
	if obj, ok := m.raw.(runtime.Object); ok {
		return obj.GetObjectKind().GroupVersionKind()
	}

	gvk := schema.GroupVersionKind{}
	apiVersion := ""
	if typ, ok := m.raw.(metav1.Type); ok {
		apiVersion = typ.GetAPIVersion()
		gvk.Kind = typ.GetKind()
	} else if m.r.Kind() == reflect.Struct {
		if val := m.r.FieldByName("APIVersion"); val.IsValid() && val.Kind() == reflect.String {
			apiVersion = val.String()
		}
		if val := m.r.FieldByName("Kind"); val.IsValid() && val.Kind() == reflect.String {
			gvk.Kind = val.String()
		}
	}
	if apiVersion != "" {
		if gv, err := schema.ParseGroupVersion(apiVersion); err == nil {
			gvk.Group = gv.Group
			gvk.Version = gv.Version
		}
	}
	return gvk
}

func (m *accessor) GetAnnotation(key string) string {
	return m.GetAnnotations()[key]
}

func (m *accessor) SetAnnotation(key, val string) {
	anno := m.GetAnnotations()
	if val == "" {
		if anno != nil {
			delete(anno, key)
			anno = nilIfEmpty(anno)
		}
	} else {
		if anno == nil {
			anno = make(map[string]string)
		}
		anno[key] = val
	}
	m.SetAnnotations(anno)
}

// getAnnotationOr returns the value of key, or of old when key is not set.
func (m *accessor) getAnnotationOr(key, old string) string {
	anno := m.GetAnnotations()
	if v := anno[key]; v != "" {
		return v
	}
	return anno[old]
}

// setAnnotationReplacing sets key and removes the older key it replaces.
func (m *accessor) setAnnotationReplacing(key, old, val string) {
	if anno := m.GetAnnotations(); anno != nil {
		if _, ok := anno[old]; ok {
			delete(anno, old)
			m.SetAnnotations(nilIfEmpty(anno))
		}
	}
	m.SetAnnotation(key, val)
}

func (m *accessor) GetUpdatedTimestamp() (*time.Time, error) {
	v := m.getAnnotationOr(AnnoKeyUpdatedTimestamp, oldAnnoKeyUpdateTimestamp)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, fmt.Errorf("invalid updated timestamp: %w", err)
	}
	t = t.UTC()
	return &t, nil
}

func (m *accessor) SetUpdatedTimestampMillis(v int64) {
	if v > 0 {
		t := time.UnixMilli(v)
		m.SetUpdatedTimestamp(&t)
	} else {
		m.SetUpdatedTimestamp(nil)
	}
}

func (m *accessor) SetUpdatedTimestamp(v *time.Time) {
	txt := ""
	if v != nil && v.Unix() != 0 {
		txt = v.UTC().Format(time.RFC3339)
	}
	m.setAnnotationReplacing(AnnoKeyUpdatedTimestamp, oldAnnoKeyUpdateTimestamp, txt)
}

func (m *accessor) GetCreatedBy() string {
	return m.getAnnotationOr(AnnoKeyCreatedBy, oldAnnoKeyCreatedBy)
}

func (m *accessor) SetCreatedBy(user string) {
	m.setAnnotationReplacing(AnnoKeyCreatedBy, oldAnnoKeyCreatedBy, user)
}

func (m *accessor) GetUpdatedBy() string {
	return m.getAnnotationOr(AnnoKeyUpdatedBy, oldAnnoKeyUpdatedBy)
}

func (m *accessor) SetUpdatedBy(user string) {
	m.setAnnotationReplacing(AnnoKeyUpdatedBy, oldAnnoKeyUpdatedBy, user)
}

func (m *accessor) GetFolder() string {
	return m.GetAnnotation(AnnoKeyFolder)
}

func (m *accessor) SetFolder(uid string) {
	m.SetAnnotation(AnnoKeyFolder, uid)
}

func (m *accessor) GetMessage() string {
	return m.GetAnnotation(AnnoKeyMessage)
}

func (m *accessor) SetMessage(msg string) {
	m.SetAnnotation(AnnoKeyMessage, msg)
}

// structField returns the named field of the object, if the object is a struct.
func (m *accessor) structField(name string) reflect.Value {
	if m.r.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	return m.r.FieldByName(name)
}

func (m *accessor) GetSpec() (spec any, err error) {
	if m.spec != nil {
		if spec = m.spec.GetSpec(); spec != nil {
			return spec, nil
		}
	}

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("error reading spec")
		}
	}()

	if f := m.structField("Spec"); f.IsValid() {
		return f.Interface(), nil
	}
	if u, ok := m.asUnstructured(); ok {
		if spec, ok = u.Object["spec"]; ok {
			return spec, nil
		}
	}
	return nil, fmt.Errorf("unable to read spec")
}

func (m *accessor) SetSpec(s any) (err error) {
	if m.spec != nil {
		return m.spec.SetSpec(s)
	}

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("error setting spec")
		}
	}()

	if f := m.structField("Spec"); f.IsValid() {
		f.Set(reflect.ValueOf(s))
		return nil
	}
	if u, ok := m.asUnstructured(); ok {
		u.Object["spec"] = s
		return nil
	}
	return fmt.Errorf("unable to set spec")
}

func (m *accessor) GetStatus() (any, error) {
	if status, ok := m.GetSubresource(subresourceStatus); ok {
		return status, nil
	}
	return nil, fmt.Errorf("unable to read status")
}

func (m *accessor) SetStatus(s any) error {
	if err := m.SetSubresource(subresourceStatus, s); err != nil {
		return fmt.Errorf("unable to set status: %w", err)
	}
	return nil
}

// notSubresources are the top-level fields of an object that are not subresources.
var notSubresources = map[string]bool{
	"apiVersion": true,
	"kind":       true,
	"metadata":   true,
	"spec":       true,
	"secure":     true,
}

// subresourceFields returns the struct fields of the object that hold subresources,
// by JSON name: exported fields other than the embedded metadata, Spec and Secure.
func (m *accessor) subresourceFields() map[string]reflect.Value {
	if m.r.Kind() != reflect.Struct {
		return nil
	}
	fields := make(map[string]reflect.Value)
	typ := m.r.Type()
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Anonymous || !f.IsExported() || f.Tag.Get("json") == "-" {
			continue
		}
		name := jsonFieldName(m.r, i)
		if notSubresources[name] || f.Name == "Spec" || f.Name == "Secure" {
			continue
		}
		fields[name] = m.r.Field(i)
	}
	return fields
}

// subresourceField returns the struct field for the named subresource. It matches
// the JSON name, or the Go field name without regard to case.
func (m *accessor) subresourceField(name string) (reflect.Value, bool) {
	fields := m.subresourceFields()
	if f, ok := fields[name]; ok {
		return f, true
	}
	for key, f := range fields {
		if strings.EqualFold(key, name) {
			return f, true
		}
	}
	return reflect.Value{}, false
}

func (m *accessor) GetSubresources() map[string]any {
	if m.subresources != nil {
		return m.subresources.GetSubresources()
	}
	res := make(map[string]any)
	if u, ok := m.asUnstructured(); ok {
		for k, v := range u.Object {
			if !notSubresources[k] {
				res[k] = v
			}
		}
		return res
	}
	for k, f := range m.subresourceFields() {
		if f.CanInterface() {
			res[k] = f.Interface()
		}
	}
	return res
}

func (m *accessor) GetSubresource(name string) (any, bool) {
	if m.subresources != nil {
		return m.subresources.GetSubresource(name)
	}
	if notSubresources[name] {
		return nil, false
	}
	if u, ok := m.asUnstructured(); ok {
		v, ok := u.Object[name]
		return v, ok
	}
	if f, ok := m.subresourceField(name); ok && f.CanInterface() {
		return f.Interface(), true
	}
	return nil, false
}

func (m *accessor) SetSubresource(name string, val any) (err error) {
	if m.subresources != nil {
		return m.subresources.SetSubresource(name, val)
	}
	if notSubresources[name] {
		return fmt.Errorf("%s is not a subresource", name)
	}
	if u, ok := m.asUnstructured(); ok {
		u.Object[name] = val
		return nil
	}

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("error setting subresource %s", name)
		}
	}()
	f, ok := m.subresourceField(name)
	if !ok || !f.CanSet() {
		return fmt.Errorf("subresource %s does not exist on %T", name, m.inner)
	}
	f.Set(reflect.ValueOf(val))
	return nil
}

func (m *accessor) FindTitle(defaultTitle string) string {
	// Spec.Title or Spec.Name
	spec := m.structField("Spec")
	if spec.Kind() == reflect.Struct {
		if title := spec.FieldByName("Title"); title.IsValid() && title.Kind() == reflect.String {
			return title.String()
		}
		if name := spec.FieldByName("Name"); name.IsValid() && name.Kind() == reflect.String {
			return name.String()
		}

		// Unstructured uses an Object field
		if object := spec.FieldByName("Object"); object.IsValid() && object.Kind() == reflect.Map {
			if value := object.MapIndex(reflect.ValueOf("title")); value.IsValid() && value.CanInterface() {
				if t, ok := reflect.TypeAssert[string](value); ok {
					return t
				}
			}
		}
	}

	// Untyped spec maps, as in UntypedObject
	if spec.Kind() == reflect.Map {
		if s, ok := reflect.TypeAssert[map[string]any](spec); ok {
			for _, key := range []string{"title", "name"} {
				if t, ok := s[key].(string); ok && t != "" {
					return t
				}
			}
		}
	}

	if obj, ok := m.asUnstructured(); ok {
		paths := [][]string{
			{"spec", "title"},
			{"spec", "name"},
			{"spec", "spec", "name"}, // global variables store their logical name here
		}
		for _, path := range paths {
			if title, ok, _ := unstructured.NestedString(obj.Object, path...); ok && title != "" {
				return title
			}
		}
	}

	if title := m.structField("Title"); title.IsValid() && title.Kind() == reflect.String {
		return title.String()
	}
	return defaultTitle
}

func (m *accessor) GetManagerProperties() (ManagerProperties, bool) {
	res := ManagerProperties{Kind: ManagerKindUnknown}
	annot := m.GetAnnotations()

	id := annot[AnnoKeyManagerIdentity]
	if id == "" {
		// Older objects name the repository in another annotation.
		if repo := annot[oldAnnoKeyRepoName]; repo != "" {
			return ManagerProperties{
				Kind:     ManagerKindRepo,
				Identity: repo,
			}, true
		}

		// Classic shim kinds (legacy file or API provisioning) have no meaningful
		// identity, so they count as managed without one. Otherwise the other
		// annotations are ignored, so an object is not marked as managed by mistake.
		if !ParseManagerKindString(annot[AnnoKeyManagerKind]).IsClassic() {
			return res, false
		}
	}
	res.Identity = id

	if v, ok := annot[AnnoKeyManagerKind]; ok {
		res.Kind = ParseManagerKindString(v)
	}
	if v, ok := annot[AnnoKeyManagerAllowsEdits]; ok {
		res.AllowsEdits = v == "true"
	}
	if v, ok := annot[AnnoKeyManagerSuspended]; ok {
		res.Suspended = v == "true"
	}
	return res, true
}

func (m *accessor) SetManagerProperties(v ManagerProperties) {
	annot := m.GetAnnotations()
	if annot == nil {
		annot = make(map[string]string, 4)
	}

	setOrDelete(annot, AnnoKeyManagerIdentity, v.Identity)
	setOrDelete(annot, AnnoKeyManagerKind, string(v.Kind))
	setOrDelete(annot, AnnoKeyManagerAllowsEdits, boolAnnotation(v.AllowsEdits))
	setOrDelete(annot, AnnoKeyManagerSuspended, boolAnnotation(v.Suspended))
	delete(annot, oldAnnoKeyRepoName)

	m.SetAnnotations(nilIfEmpty(annot))
}

func (m *accessor) GetSourceProperties() (SourceProperties, bool) {
	var (
		res   SourceProperties
		found bool
	)

	annot := m.GetAnnotations()
	if annot == nil {
		return res, false
	}

	if path := firstNonEmpty(annot, AnnoKeySourcePath, oldAnnoKeyRepoPath); path != "" {
		res.Path = path
		found = true
	}
	if hash := firstNonEmpty(annot, AnnoKeySourceChecksum, oldAnnoKeyRepoHash); hash != "" {
		res.Checksum = hash
		found = true
	}

	t, ok := annot[AnnoKeySourceTimestamp]
	if !ok {
		t = annot[oldAnnoKeyRepoTimestamp]
	}
	if t != "" {
		if millis, err := strconv.ParseInt(t, 10, 64); err == nil {
			res.TimestampMillis = millis
			found = true
		}
	}

	return res, found
}

func (m *accessor) SetSourceProperties(v SourceProperties) {
	annot := m.GetAnnotations()
	if annot == nil {
		annot = make(map[string]string, 3)
	}

	setOrDelete(annot, AnnoKeySourcePath, v.Path)
	setOrDelete(annot, AnnoKeySourceChecksum, v.Checksum)
	ts := ""
	if v.TimestampMillis > 0 {
		ts = strconv.FormatInt(v.TimestampMillis, 10)
	}
	setOrDelete(annot, AnnoKeySourceTimestamp, ts)

	m.SetAnnotations(nilIfEmpty(annot))
}

// nolint:gocognit
func (m *accessor) GetSecureValues() (vals InlineSecureValues, err error) {
	if s, ok := m.raw.(interface{ GetSecureValues() InlineSecureValues }); ok {
		return s.GetSecureValues(), nil
	}

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("error reading secure values")
		}
	}()

	var property any // a map or a struct

	f := m.structField("Secure")
	if f.IsValid() {
		property = f.Interface()
	} else if u, ok := m.asUnstructured(); ok {
		property = u.Object["secure"]
	}

	if property == nil {
		return nil, nil
	}

	if vals, ok := property.(InlineSecureValues); ok {
		return vals, nil
	}

	if u, ok := property.(map[string]any); ok {
		vals = make(InlineSecureValues, len(u))
		for k, v := range u {
			inline, ok := v.(InlineSecureValue)
			if !ok {
				sv, ok := v.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("unsupported nested secure value: %T", v)
				}
				inline.Name, _, _ = unstructured.NestedString(sv, "name")
				inline.Remove, _, _ = unstructured.NestedBool(sv, "remove")
				if create, _, _ := unstructured.NestedString(sv, "create"); create != "" {
					inline.Create = NewSecretValue(create)
					if desc, ok := sv["description"].(string); ok && desc != "" {
						inline.Description = &desc
					} else if desc, ok := sv["description"].(*string); ok && desc != nil && *desc != "" {
						inline.Description = desc
					}
				}
			}
			vals[k] = inline
		}
		return vals, nil
	}

	if f.Kind() == reflect.Struct {
		vals = make(InlineSecureValues, f.NumField())
		for i := range f.NumField() {
			val := f.Field(i)
			if !val.IsValid() || !val.CanInterface() {
				return nil, fmt.Errorf("value not an interface")
			}
			inline, ok := reflect.TypeAssert[InlineSecureValue](val)
			if !ok {
				return nil, fmt.Errorf("secure property must be InlineSecureValue (found: %T)", val.Interface())
			}
			if inline.IsZero() {
				continue
			}
			vals[jsonFieldName(f, i)] = inline
		}
		return vals, nil
	}

	return nil, fmt.Errorf("secure value saved in unsupported type: %T", property)
}

func (m *accessor) SetSecureValues(vals InlineSecureValues) (err error) {
	if s, ok := m.raw.(interface {
		SetSecureValues(InlineSecureValues) error
	}); ok {
		return s.SetSecureValues(vals)
	}

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("error writing secure values")
		}
	}()

	f := m.structField("Secure")
	if f.IsValid() && f.CanSet() {
		if f.Kind() != reflect.Struct {
			f.Set(reflect.ValueOf(vals))
			return nil
		}
		keys := make(map[string]bool, len(vals))
		for k := range vals {
			keys[k] = true
		}
		for i := range f.NumField() {
			val := f.Field(i)
			if !val.IsValid() || !val.CanInterface() || !val.CanSet() {
				return fmt.Errorf("invalid secure value: %v", val)
			}
			k := jsonFieldName(f, i)
			val.Set(reflect.ValueOf(vals[k]))
			delete(keys, k)
		}
		if len(keys) > 0 {
			return fmt.Errorf("invalid secure value key: %v", keys)
		}
		return nil
	}

	if u, ok := m.asUnstructured(); ok {
		u.Object["secure"] = vals
		return nil
	}

	return fmt.Errorf("unable to set secure values on %T", m.raw)
}

// nilIfEmpty returns nil for an empty map, so the field is left out of the
// serialized object rather than written as {}.
func nilIfEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

func setOrDelete(m map[string]string, key, val string) {
	if val == "" {
		delete(m, key)
	} else {
		m[key] = val
	}
}

func firstNonEmpty(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}

func boolAnnotation(b bool) string {
	if b {
		return strconv.FormatBool(b)
	}
	return ""
}

func jsonFieldName(f reflect.Value, idx int) string {
	field := f.Type().Field(idx)
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	if name == "" {
		return field.Name
	}
	return name
}

// ManagerProperties identify the tool that manages a resource.
type ManagerProperties struct {
	// The kind of manager, which is responsible for managing the resource.
	// Examples include "git", "terraform", "kubectl", etc.
	Kind ManagerKind `json:"kind,omitempty"`

	// The identity of the manager, which refers to a specific instance of the manager.
	// The format & the value depends on the manager kind.
	Identity string `json:"id,omitempty"`

	// AllowsEdits indicates whether the manager allows edits to the resource.
	// If set to true, it means that other requesters can edit the resource.
	AllowsEdits bool `json:"allowEdits,omitempty"`

	// Suspended indicates whether the manager is suspended.
	// If set to true, then the manager skip updates to the resource.
	Suspended bool `json:"suspended,omitempty"`
}

// ManagerKind is the type of manager, which is responsible for managing the resource.
// It can be a user or a tool or a generic API client.
// +enum
type ManagerKind string

// Known values for ManagerKind.
const (
	ManagerKindUnknown   ManagerKind = ""
	ManagerKindRepo      ManagerKind = "repo"
	ManagerKindTerraform ManagerKind = "terraform"
	ManagerKindKubectl   ManagerKind = "kubectl"
	ManagerKindPlugin    ManagerKind = "plugin"
	ManagerKindGrafana   ManagerKind = "grafana"

	// ManagerKindFileProvisioning marks resources configured by a file the instance was
	// started with. Unlike ManagerKindClassicFP it is not a migration shim.
	ManagerKindFileProvisioning ManagerKind = "file-provisioning"

	// ManagerKindClassicFP marks resources that originate from the
	// legacy on-disk file provisioning system (dashboards, folders, correlations,
	// alerting with the "file" provenance). The manager identity, when present, is
	// the provisioner/reader name from the provisioning config. Previously this was
	// a "file:" prefix.
	//
	// Deprecated: shim/migration path only. New resources should use a real manager
	// kind (repo, terraform, kubectl, ...).
	ManagerKindClassicFP ManagerKind = "classic-file-provisioning"

	// ManagerKindClassicAPI marks resources created through the legacy provisioning
	// HTTP API (alerting "api" provenance) where the concrete tool that made the
	// call was not recorded, so there is no meaningful manager identity.
	//
	// Deprecated: shim/migration path only. Prefer ManagerKindTerraform,
	// ManagerKindKubectl, etc. for new resources.
	ManagerKindClassicAPI ManagerKind = "classic-api-provisioning"

	// ManagerKindClassicConvertedPrometheus marks resources imported by the Grafana
	// Alerting "Convert Prometheus" API, which converts Prometheus/Mimir/Cortex rule
	// groups into Grafana-managed rules (alerting "converted_prometheus" provenance).
	// The import has no owning manager instance, so there is no manager identity.
	//
	// Deprecated: shim/migration path only.
	ManagerKindClassicConvertedPrometheus ManagerKind = "classic-converted-prometheus"
)

// ParseManagerKindString parses a string into one of the ManagerKind values above.
// For any other value it returns ManagerKindUnknown.
func ParseManagerKindString(v string) ManagerKind {
	switch v {
	case string(ManagerKindRepo):
		return ManagerKindRepo
	case string(ManagerKindTerraform):
		return ManagerKindTerraform
	case string(ManagerKindKubectl):
		return ManagerKindKubectl
	case string(ManagerKindPlugin):
		return ManagerKindPlugin
	case string(ManagerKindGrafana):
		return ManagerKindGrafana
	case string(ManagerKindFileProvisioning):
		return ManagerKindFileProvisioning
	case string(ManagerKindClassicFP): // nolint:staticcheck
		return ManagerKindClassicFP // nolint:staticcheck
	case string(ManagerKindClassicAPI): // nolint:staticcheck
		return ManagerKindClassicAPI // nolint:staticcheck
	case string(ManagerKindClassicConvertedPrometheus): // nolint:staticcheck
		return ManagerKindClassicConvertedPrometheus // nolint:staticcheck
	default:
		return ManagerKindUnknown
	}
}

// IsClassic returns true for shim kinds that represent legacy provisioning
// mechanisms (file/API provisioning, converted Prometheus). These origins have no
// stable per-instance manager, so unlike other kinds they are considered managed
// even without a manager Identity. Because their identity is absent or unstable, it
// must not be treated as immutable the way user-defined identities are.
func (k ManagerKind) IsClassic() bool {
	switch k { //nolint:staticcheck
	case ManagerKindClassicFP, ManagerKindClassicAPI, ManagerKindClassicConvertedPrometheus:
		return true
	default:
		return false
	}
}

// SourceProperties identify the source of a provisioned resource.
// Managers use them to reconcile data from a source to Grafana.
// Not all managers use these properties, some (like Terraform) don't have a concept of a source.
type SourceProperties struct {
	// The path to the source of the resource.
	// Can be a file path, a URL, etc.
	Path string `json:"path,omitempty"`

	// The checksum of the source of the resource.
	// An example could be a git commit hash.
	Checksum string `json:"checksum,omitempty"`

	// The unix millis timestamp of the source of the resource.
	// An example could be the file modification time.
	TimestampMillis int64 `json:"timestampMillis,omitempty"`
}
