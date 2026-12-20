package manifestutil

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"k8s.io/kube-openapi/pkg/spec3"
)

// NameSettingsOperations fills missing IDs on legacy app settings routes.
// Callers own the path map, but the operations may belong to a shared manifest.
// proxyNames retains plugin.json parameter names when paths use positional placeholders.
func NameSettingsOperations(paths map[string]spec3.PathProps, proxyNames map[string]string) {
	used := map[string]bool{}
	for _, props := range paths {
		for _, slot := range OperationSlots(&props) {
			if op := *slot; op != nil {
				used[op.OperationId] = true
			}
		}
	}
	// Different paths can produce the same name. Reserve declared IDs first
	// and break ties in path order, independent of plugin.json route order.
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		relative, ok := strings.CutPrefix(strings.TrimPrefix(path, "/"), "namespaces/{namespace}/app/{name}/")
		subresource, tail, _ := strings.Cut(relative, "/")
		if !ok || (subresource != "resources" && subresource != "proxy") {
			continue
		}
		if name, ok := proxyNames[path]; ok {
			tail = name
		}
		props := paths[path]
		for method, slot := range OperationSlots(&props) {
			if *slot == nil || (*slot).OperationId != "" {
				continue
			}
			base := subresourceOperationID(method, subresource, tail)
			id := base
			for n := 2; used[id]; n++ {
				id = base + strconv.Itoa(n)
			}
			used[id] = true
			op := **slot
			op.OperationId = id
			*slot = &op
		}
		paths[path] = props
	}
}

// OperationSlots returns the method fields of a path, including absent methods.
func OperationSlots(p *spec3.PathProps) map[string]**spec3.Operation {
	return map[string]**spec3.Operation{
		http.MethodGet: &p.Get, http.MethodHead: &p.Head, http.MethodPost: &p.Post,
		http.MethodPut: &p.Put, http.MethodPatch: &p.Patch, http.MethodDelete: &p.Delete,
		http.MethodOptions: &p.Options, http.MethodTrace: &p.Trace,
	}
}

func subresourceOperationID(method, subresource, path string) string {
	var id strings.Builder
	id.WriteString(subresource)
	words := strings.FieldsFunc(strings.ToLower(method)+"/"+path, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, word := range words {
		first, size := utf8.DecodeRuneInString(word)
		id.WriteRune(unicode.ToUpper(first))
		id.WriteString(word[size:])
	}
	if strings.HasSuffix(path, "/") {
		id.WriteString("TrailingSlash")
	}
	return id.String()
}
