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
}

// scanCUE records the authz.subresource fields of a CUE file and its role grants of a kind and
// subresource.
func (u *subresourceUses) scanCUE(rel string, data []byte) {
	f, err := parser.ParseFile(rel, data, parser.ParseComments)
	if err != nil {
		return
	}
	var labels []string
	ast.Walk(f, func(n ast.Node) bool {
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
				u.grants = append(u.grants, roleGrant{at, sub})
			}
		}
		labels = append(labels, label)
		return true
	}, func(n ast.Node) {
		if _, ok := n.(*ast.Field); ok {
			labels = labels[:len(labels)-1]
		}
	})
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

// findings reports the uses. A plugin with CUE files generates its JSON from them: its JSON is
// reported only if no CUE file declares a subresource.
func (u *subresourceUses) findings(guide string, hasCUE bool) []Finding {
	const regrant = "Grant the resource's verb to the roles that need the route."
	var fs []Finding
	if len(u.declared) > 0 {
		fs = append(fs, Finding{Name: "Route `authz.subresource`", Action: ActionManual, Guide: guide + "#routes-and-admission", Uses: u.declared,
			Note: "Remove it and regenerate: v3 checks a declared route by its resource and verb only, and its CUE schema rejects the field. " + regrant})
	}
	var grants []Pos
	for _, g := range u.grants {
		if u.unrouted[g.sub] {
			grants = append(grants, g.pos)
		}
	}
	if len(grants) > 0 {
		fs = append(fs, Finding{Name: "Role grant of a declared subresource", Action: ActionManual, Guide: guide + "#routes-and-admission", Uses: grants,
			Note: "In v3 a role's `Kind/name` grants a route of the kind whose path starts with `name`, and no route of the kind does: " +
				"grant the verb on the kind, which the route's check uses now."})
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
