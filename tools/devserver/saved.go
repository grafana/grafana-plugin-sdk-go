package devserver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// DefaultResourcesDir is where a plugin keeps its saved resources, relative to the plugin's
// directory.
const DefaultResourcesDir = "testdata/resources"

// WithResourcesDir reads saved resources from dir, an absolute path (see DefaultResourcesDir).
// The directory need not exist.
func WithResourcesDir(dir string) Option {
	return func(s *Server) { s.resourcesDir = dir }
}

// A resources directory holds one JSON file for each saved object, as Grafana would read it from
// storage, at the path of its group, namespace, resource and name:
//
//	testdata/resources/
//	  <group>/namespaces/<namespace>/<resource>/<name>.json   a namespaced object
//	  <group>/<resource>/<name>.json                          a cluster-scoped object
//
// A name can end in ~<variant>: the object is still called <name>, and each variant is a file of
// its own. No Kubernetes name contains ~, so a variant never hides an object.
//
// A secure value can hold its decrypted value in a __decrypted field, a template (see renderer):
//
//	"secure": {"apiToken": {"name": "my-token", "__decrypted": "${{ env `API_TOKEN` }}"}}
//
// The field is removed from the object, and the rendered value is sent as the object's decrypted
// secure value with each call that carries the object.
const variantSeparator = "~"

// maxResourceFileSize bounds a saved resource. They are hand-written objects.
const maxResourceFileSize = 4 << 20

// savedObject is one saved resource.
type savedObject struct {
	// File is the file's path in the resources directory, with forward slashes.
	File      string `json:"file"`
	Group     string `json:"group"`
	Namespace string `json:"namespace,omitempty"`
	Resource  string `json:"resource"`
	// Name is the object's name, without the variant.
	Name    string `json:"name"`
	Variant string `json:"variant,omitempty"`
	// APIVersion and Kind are the object's, as saved.
	APIVersion string `json:"apiVersion,omitempty"`
	Kind       string `json:"kind,omitempty"`
	// RV is the object's resource version: metadata.resourceVersion, or a hash of the file.
	RV string `json:"resourceVersion,omitempty"`
	// Error says why the file cannot be read as an object.
	Error string `json:"error,omitempty"`
	// Requests are the requests the manifest declares on the object, at its saved version.
	Requests []savedRequest `json:"requests,omitempty"`
	// Content is the file as written, when it is valid JSON, for the page to edit.
	Content jsontext.Value `json:"content,omitempty"`

	raw []byte
	// decrypted are the secure values' __decrypted templates, by key, which the dev server
	// renders and sends as the object's decrypted secure values.
	decrypted map[string]string
}

// decryptedField is the field of a secure value in a saved resource that holds its decrypted
// value, which Grafana keeps in its secret store rather than in the object.
const decryptedField = "__decrypted"

// savedRequest is a request the page can make on a saved object.
type savedRequest struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	// Label says what the request does, such as "health" or "describe".
	Label string `json:"label"`
	Body  any    `json:"body,omitempty"`
}

// version returns the version part of the object's apiVersion.
func (o savedObject) version() string {
	_, version, _ := strings.Cut(o.APIVersion, "/")
	return version
}

// pathName is the name in a request's path: the name with its variant.
func (o savedObject) pathName() string {
	if o.Variant == "" {
		return o.Name
	}
	return o.Name + variantSeparator + o.Variant
}

// splitVariant splits a name from a path or a file into the object's name and its variant.
func splitVariant(name string) (string, string) {
	name, variant, _ := strings.Cut(name, variantSeparator)
	return name, variant
}

// savedFile returns the path in dir of the file for an object, or an error if a part would leave
// the directory.
func savedFile(dir, group, namespace, resource, name string) (string, error) {
	parts := []string{group}
	if namespace != "" {
		parts = append(parts, "namespaces", namespace)
	}
	parts = append(parts, resource, name+".json")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, `/\`) {
			return "", fmt.Errorf("%q is not a valid path segment", p)
		}
	}
	return filepath.Join(append([]string{dir}, parts...)...), nil
}

// readSaved reads the saved object for a request. name is the name in the path, with its variant.
// It returns fs.ErrNotExist if there is none.
func readSaved(dir, group, namespace, resource, name string) (savedObject, error) {
	if dir == "" {
		return savedObject{}, fs.ErrNotExist
	}
	path, err := savedFile(dir, group, namespace, resource, name)
	if err != nil {
		return savedObject{}, err
	}
	o := newSavedObject(dir, path, group, namespace, resource, name)
	if o.Error != "" {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return o, fs.ErrNotExist
		}
		return o, errors.New(o.Error)
	}
	return o, nil
}

// newSavedObject reads the file at path as the saved object at group, namespace, resource and
// name (with its variant). A file that cannot be read has an Error.
func newSavedObject(dir, path, group, namespace, resource, pathName string) savedObject {
	rel, _ := filepath.Rel(dir, path)
	o := savedObject{File: filepath.ToSlash(rel), Group: group, Namespace: namespace, Resource: resource}
	o.Name, o.Variant = splitVariant(pathName)
	if info, err := os.Stat(path); err == nil && info.Size() > maxResourceFileSize {
		o.Error = "the file is larger than 4 MiB"
		return o
	}
	content, err := os.ReadFile(path) //nolint:gosec // a file in the user's own resources directory
	if err != nil {
		o.Error = err.Error()
		return o
	}
	if err := o.read(content); err != nil {
		o.Error = err.Error()
	}
	if v := jsontext.Value(content); v.IsValid() {
		o.Content = v
	}
	return o
}

// read checks content as the object o names, and fills in its type, revision and raw JSON.
func (o *savedObject) read(content []byte) error {
	if o.Name == "" {
		return errors.New("the file name has no object name before " + variantSeparator)
	}
	raw := jsontext.Value(content)
	if !raw.IsValid() {
		var v any
		if err := json.Unmarshal(content, &v); err != nil {
			return err
		}
		return errors.New("not valid JSON")
	}
	object, meta, err := readObject(raw)
	if err != nil {
		return err
	}
	if object == nil {
		return errors.New("a saved resource is a JSON object")
	}
	group, version, ok := strings.Cut(meta.APIVersion, "/")
	switch {
	case !ok || version == "":
		return fmt.Errorf("apiVersion %q: use %s/<version>", meta.APIVersion, o.Group)
	case group != o.Group:
		return fmt.Errorf("apiVersion %q is not in the folder's group, %s", meta.APIVersion, o.Group)
	case meta.Kind == "":
		return errors.New("the object has no kind")
	case meta.Metadata.Name != "" && meta.Metadata.Name != o.Name:
		return fmt.Errorf("metadata.name is %q, and the file is named for %q", meta.Metadata.Name, o.Name)
	case meta.Metadata.Namespace != "" && meta.Metadata.Namespace != o.Namespace:
		if o.Namespace == "" {
			return fmt.Errorf("metadata.namespace is %q, and the file is in no namespace folder", meta.Metadata.Namespace)
		}
		return fmt.Errorf("metadata.namespace is %q, and the file is in namespaces/%s", meta.Metadata.Namespace, o.Namespace)
	}
	if object, o.decrypted, err = splitDecrypted(object); err != nil {
		return err
	}
	o.APIVersion, o.Kind = meta.APIVersion, meta.Kind
	o.RV = meta.Metadata.ResourceVersion
	if o.RV == "" {
		// A change to a __decrypted template must retire the cached instance too.
		sum := sha256.Sum256(content)
		o.RV = "dev-" + hex.EncodeToString(sum[:6])
	}
	if meta.Metadata.Name == "" || (meta.Metadata.Namespace == "" && o.Namespace != "") || meta.Metadata.ResourceVersion == "" {
		// A stored object has its name, namespace and resource version: fill in what the file
		// leaves to its path.
		var err error
		if object, err = withMetadata(object, o.Name, o.Namespace, o.RV); err != nil {
			return err
		}
	}
	o.raw = object
	return nil
}

func (o savedObject) checkKind(kind string) error {
	if o.Kind != kind {
		return fmt.Errorf("expected kind %q, got %q", kind, o.Kind)
	}
	return nil
}

// splitDecrypted removes the __decrypted field from each secure value of a JSON object, and
// returns the object and the removed values by key.
func splitDecrypted(object []byte) ([]byte, map[string]string, error) {
	if !strings.Contains(string(object), `"`+decryptedField+`"`) {
		return object, nil, nil
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(object, &fields); err != nil {
		return nil, nil, err
	}
	raw, ok := fields["secure"]
	if !ok || raw.Kind() == 'n' {
		return object, nil, nil
	}
	var secure map[string]map[string]jsontext.Value
	if err := json.Unmarshal(raw, &secure); err != nil {
		return nil, nil, fmt.Errorf("secure: %w", err)
	}
	decrypted := map[string]string{}
	for key, value := range secure {
		v, ok := value[decryptedField]
		if !ok {
			continue
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return nil, nil, fmt.Errorf("secure.%s.%s: a string", key, decryptedField)
		}
		decrypted[key] = s
		delete(value, decryptedField)
	}
	if len(decrypted) == 0 {
		return object, nil, nil
	}
	var err error
	if fields["secure"], err = json.Marshal(secure, json.Deterministic(true)); err != nil {
		return nil, nil, err
	}
	object, err = json.Marshal(fields, json.Deterministic(true))
	return object, decrypted, err
}

// withMetadata sets metadata.name, metadata.namespace (unless namespace is empty) and
// metadata.resourceVersion of a JSON object.
func withMetadata(object []byte, name, namespace, rv string) ([]byte, error) {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(object, &fields); err != nil {
		return nil, err
	}
	metadata := map[string]jsontext.Value{}
	if raw, ok := fields["metadata"]; ok && raw.Kind() != 'n' {
		if err := json.Unmarshal(raw, &metadata); err != nil {
			return nil, fmt.Errorf("metadata: %w", err)
		}
	}
	set := func(key, value string) error {
		encoded, err := json.Marshal(value)
		metadata[key] = encoded
		return err
	}
	if err := set("name", name); err != nil {
		return nil, err
	}
	if namespace != "" {
		if err := set("namespace", namespace); err != nil {
			return nil, err
		}
	}
	if err := set("resourceVersion", rv); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(metadata, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	fields["metadata"] = encoded
	return json.Marshal(fields, json.Deterministic(true))
}

// resourcesResponse is the body of GET /api/resources.
type resourcesResponse struct {
	// Dir is the resources directory, as an absolute path. It is empty if there is none.
	Dir    string `json:"dir"`
	Exists bool   `json:"exists"`
	// Resources are the saved objects, sorted by file.
	Resources []savedObject `json:"resources"`
}

func (s *Server) handleResources(w http.ResponseWriter, _ *http.Request) {
	resp, err := readSavedResources(s.resourcesDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if manifest, err := s.readManifest(); err == nil && manifest != nil {
		for i := range resp.Resources {
			resp.Resources[i].Requests = savedRequests(manifest, resp.Resources[i])
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// readSavedResources reads every saved resource in dir. It reads them on each call, so edits
// show without a restart.
func readSavedResources(dir string) (resourcesResponse, error) {
	resp := resourcesResponse{Dir: dir, Resources: []savedObject{}}
	if dir == "" {
		return resp, nil
	}
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return resp, nil
	}
	if err != nil {
		return resp, err
	}
	if !info.IsDir() {
		return resp, errors.New(dir + " is not a directory")
	}
	resp.Exists = true
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".json") || !d.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		name := strings.TrimSuffix(parts[len(parts)-1], ".json")
		switch {
		case len(parts) == 3:
			resp.Resources = append(resp.Resources, newSavedObject(dir, path, parts[0], "", parts[1], name))
		case len(parts) == 5 && parts[1] == "namespaces":
			resp.Resources = append(resp.Resources, newSavedObject(dir, path, parts[0], parts[2], parts[3], name))
		default:
			resp.Resources = append(resp.Resources, savedObject{
				File:  filepath.ToSlash(rel),
				Error: "not in <group>/namespaces/<namespace>/<resource>/ or <group>/<resource>/",
			})
		}
		return nil
	})
	slices.SortFunc(resp.Resources, func(a, b savedObject) int { return strings.Compare(a.File, b.File) })
	return resp, err
}

// listSaved returns the saved objects of a resource in a namespace, without variants, in name
// order. A file that cannot be read is an error.
func listSaved(dir, group, namespace, resource string) ([]savedObject, error) {
	if dir == "" {
		return nil, nil
	}
	folder, err := savedFile(dir, group, namespace, resource, "x")
	if err != nil {
		return nil, err
	}
	folder = filepath.Dir(folder)
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var objects []savedObject
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !e.Type().IsRegular() || strings.Contains(name, variantSeparator) {
			continue
		}
		o := newSavedObject(dir, filepath.Join(folder, e.Name()), group, namespace, resource, name)
		if o.Error != "" {
			return nil, fmt.Errorf("%s: %s", o.File, o.Error)
		}
		objects = append(objects, o)
	}
	return objects, nil
}
