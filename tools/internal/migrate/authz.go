package migrate

import (
	"bytes"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/parser"
)

// authzSubresourceExtension is the route extension grafana-app-sdk wrote from a route's
// authz.subresource. v3 checks a declared route by its resource and verb only.
const authzSubresourceExtension = "x-grafana-declared-authz-subresource"

// generatedLine is the line that marks a generated Go file.
var generatedLine = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)

// subresourceUses are the declared route subresources a plugin uses, which v3 does not check.
type subresourceUses struct {
	declared []Pos // authz.subresource fields in CUE
	// unrouted are the declared subresources that are not the first path segment of their kind
	// route: in v3 a role cannot grant them.
	unrouted map[string]bool
	grants   []roleGrant // role grants of a kind and subresource, Kind/sub
	goUses   []Pos       // the extension in hand-written Go
	jsonUses []Pos       // the extension in JSON, which CUE generates if the plugin has it
}

// roleGrant is a role's grant of a kind and one of its subresources.
type roleGrant struct {
	pos Pos
	sub string
	// elem is the grant's element of the role's kinds list, nil if the grant is not one.
	elem *ast.StructLit
}

// scanCUE records the authz.subresource fields of a CUE file and its role grants of a kind and
// subresource.
func (u *subresourceUses) scanCUE(rel string, data []byte) {
	f, err := parser.ParseFile(rel, data, parser.ParseComments)
	if err != nil {
		return
	}
	var labels []string
	var nodes []ast.Node
	ast.Walk(f, func(n ast.Node) bool {
		nodes = append(nodes, n)
		field, ok := n.(*ast.Field)
		if !ok {
			return true
		}
		label, _, _ := ast.LabelName(field.Label)
		value, _ := field.Value.(*ast.BasicLit)
		s, isString := "", false
		if value != nil {
			var err error
			s, err = strconv.Unquote(value.Value)
			isString = err == nil
		}
		at := Pos{File: rel, Line: field.Pos().Line()}
		switch {
		case label == "subresource" && len(labels) > 0 && labels[len(labels)-1] == "authz" && slices.Contains(labels, "routes"):
			u.declared = append(u.declared, at)
			if isString && s != routeSegment(labels) {
				if u.unrouted == nil {
					u.unrouted = make(map[string]bool)
				}
				u.unrouted[s] = true
			}
		case label == "kind" && isString && slices.Contains(labels, "roles"):
			if _, sub, ok := strings.Cut(s, "/"); ok {
				u.grants = append(u.grants, roleGrant{pos: at, sub: sub, elem: listElement(nodes)})
			}
		}
		labels = append(labels, label)
		return true
	}, func(n ast.Node) {
		nodes = nodes[:len(nodes)-1]
		if _, ok := n.(*ast.Field); ok {
			labels = labels[:len(labels)-1]
		}
	})
}

// listElement returns the struct that holds the field on top of the walk's nodes when the struct
// is an element of a list.
func listElement(nodes []ast.Node) *ast.StructLit {
	if len(nodes) < 3 {
		return nil
	}
	st, ok := nodes[len(nodes)-2].(*ast.StructLit)
	if _, inList := nodes[len(nodes)-3].(*ast.ListLit); !ok || !inList {
		return nil
	}
	return st
}

// routeSegment returns the first path segment of the kind route an authz field is in, from the
// labels above it: routes, the path, the method and authz. It is empty for a version route, under
// routes: namespaced or cluster, which no role grant names.
func routeSegment(labels []string) string {
	if len(labels) < 4 || labels[len(labels)-4] != "routes" {
		return ""
	}
	return firstSegment(labels[len(labels)-3])
}

// firstSegment returns the first segment of a route path.
func firstSegment(p string) string {
	s, _, _ := strings.Cut(strings.Trim(p, "/"), "/")
	return s
}

// scanFile records the extension in a hand-written Go file or a JSON file.
func (u *subresourceUses) scanFile(rel string, data []byte) {
	if !bytes.Contains(data, []byte(authzSubresourceExtension)) {
		return
	}
	isGo := strings.HasSuffix(rel, ".go")
	if isGo && (strings.HasSuffix(rel, "_gen.go") || generatedLine.Match(data)) {
		return
	}
	for i, line := range bytes.Split(data, []byte("\n")) {
		if !bytes.Contains(line, []byte(authzSubresourceExtension)) {
			continue
		}
		at := Pos{File: rel, Line: i + 1}
		if isGo {
			u.goUses = append(u.goUses, at)
		} else {
			u.jsonUses = append(u.jsonUses, at)
		}
	}
}

// noteSubresourceGrant is what to do with a role's grant of a subresource that a route declared.
const noteSubresourceGrant = "In v3 a role's `Kind/name` grants a route of the kind whose path starts with `name`, and no route of the kind does: " +
	"grant the verb on the kind, which the route's check uses now, if the role needs the route."

// grantEdits removes each role grant in a CUE file that names a subresource a route declared:
// it grants no route in v3, and generate rejects it. A TODO(v3) comment above the line keeps the
// grant. A grant that is not an element of a list stays, with the comment.
func (u *subresourceUses) grantEdits(rel string, data []byte) []edit {
	var edits []edit
	for _, g := range u.grants {
		if g.pos.File != rel || !u.unrouted[g.sub] {
			continue
		}
		note := noteSubresourceGrant
		at := lineStart(data, g.pos.Line)
		var remove []edit
		if g.elem != nil {
			start, end := g.elem.Pos().Offset(), g.elem.End().Offset()
			note = "migrate removed `" + string(data[start:end]) + "`. " + note
			remove = append(remove, removeListElement(data, start, end))
			at = bytes.LastIndexByte(data[:remove[0].start], '\n') + 1
		}
		if at < 0 {
			continue
		}
		line := data[at:]
		if i := bytes.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		indent := line[:len(line)-len(bytes.TrimLeft(line, " \t"))]
		edits = append(edits, edit{start: at, end: at,
			text: string(indent) + "// TODO(v3): Role grant of a declared subresource: " + note + "\n"})
		// After the comment: an edit that starts where an earlier one ends is applied after it.
		edits = append(edits, remove...)
	}
	return edits
}

// lineStart returns the offset of a 1-based line, or -1 if data has fewer lines.
func lineStart(data []byte, line int) int {
	off := 0
	for range line - 1 {
		i := bytes.IndexByte(data[off:], '\n')
		if i < 0 {
			return -1
		}
		off += i + 1
	}
	return off
}

// findings reports the uses. A plugin with CUE files generates its JSON from them: its JSON is
// reported only if no CUE file declares a subresource.
func (u *subresourceUses) findings(guide string, hasCUE bool) []Finding {
	const regrant = "Grant the resource's verb to the roles that need the route."
	var fs []Finding
	var grants []Pos
	for _, g := range u.grants {
		if u.unrouted[g.sub] {
			grants = append(grants, g.pos)
		}
	}
	if len(grants) > 0 {
		fs = append(fs, Finding{Name: "Role grant of a declared subresource", Action: ActionManual, Guide: guide + "#routes-and-admission", Uses: grants,
			Note: noteSubresourceGrant + " v3 rejects the grant. migrate without --check removes it and keeps it in a TODO(v3) comment."})
	}
	raw := u.goUses
	if !hasCUE || len(u.declared) == 0 {
		raw = append(raw, u.jsonUses...)
	}
	if len(raw) > 0 {
		fs = append(fs, Finding{Name: "`" + authzSubresourceExtension + "`", Action: ActionManual, Guide: guide + "#routes-and-admission", Uses: raw,
			Note: "v3 ignores the extension: a route's declared check uses only `x-grafana-declared-authz-resource` and `x-grafana-declared-authz-verb`. " +
				"Remove it. " + regrant})
	}
	return fs
}
