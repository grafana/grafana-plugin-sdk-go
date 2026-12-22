package migrate

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	cueload "cuelang.org/go/cue/load"
)

// opsMismatch is a kind's app-sdk mutation or validation whose versions list different
// operations. v3 declares one operations list for a kind's hook, so the plugin.cue that
// migrate writes declares union for each of the versions.
type opsMismatch struct {
	kind, hook string // hook is mutation or validation
	versions   []versionOps
	union      []string
}

// versionOps are the operations one version of a kind lists for a hook, and where.
type versionOps struct {
	version string
	ops     []string
	pos     Pos
}

// admissionMismatches evaluates the CUE package in dir and returns the kinds of its app-sdk
// `manifest` root whose versions list different operations for a hook. It returns nil if the
// package does not evaluate.
func admissionMismatches(root, dir string) []opsMismatch {
	insts := cueload.Instances([]string{"."}, &cueload.Config{Dir: filepath.Join(root, filepath.FromSlash(dir))})
	if len(insts) != 1 || insts[0].Err != nil {
		return nil
	}
	versions, err := cuecontext.New().BuildInstance(insts[0]).LookupPath(cue.ParsePath("manifest.versions")).Fields()
	if err != nil {
		return nil
	}
	type key struct{ kind, hook string }
	var order []key
	found := map[key][]versionOps{}
	for versions.Next() {
		version := versions.Selector().Unquoted()
		kinds, err := versions.Value().LookupPath(cue.ParsePath("kinds")).List()
		if err != nil {
			continue
		}
		for kinds.Next() {
			k := kinds.Value()
			kind, err := k.LookupPath(cue.ParsePath("kind")).String()
			if err != nil {
				continue
			}
			for _, hook := range []string{"mutation", "validation"} {
				v := k.LookupPath(cue.MakePath(cue.Str(hook), cue.Str("operations")))
				var ops []string
				if !v.Exists() || v.Decode(&ops) != nil {
					continue
				}
				key := key{kind, hook}
				if found[key] == nil {
					order = append(order, key)
				}
				pos := Pos{File: path.Join(dir, filepath.Base(v.Pos().Filename())), Line: v.Pos().Line()}
				if rel, err := filepath.Rel(root, v.Pos().Filename()); err == nil && !strings.HasPrefix(rel, "..") {
					pos.File = filepath.ToSlash(rel)
				}
				found[key] = append(found[key], versionOps{version, operations(ops), pos})
			}
		}
	}
	var out []opsMismatch
	for _, key := range order {
		vs := found[key]
		var all []string
		same := true
		for _, v := range vs {
			all = append(all, v.ops...)
			same = same && slices.Equal(v.ops, vs[0].ops)
		}
		if !same {
			out = append(out, opsMismatch{kind: key.kind, hook: key.hook, versions: vs, union: operations(all)})
		}
	}
	return out
}

// operations returns app-sdk's operations as v3 names them, in upper case, once each and in
// Kubernetes' order. "*" stands alone: it covers the named operations.
func operations(ops []string) []string {
	var out []string
	for _, op := range ops {
		op = strings.ToUpper(op)
		if op == "*" {
			return []string{"*"}
		}
		if !slices.Contains(out, op) {
			out = append(out, op)
		}
	}
	rank := func(op string) int {
		if i := slices.Index([]string{"CREATE", "UPDATE", "DELETE", "CONNECT"}, op); i >= 0 {
			return i
		}
		return 4
	}
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

// listed says which operations each version lists: "v1: CREATE; v2: CREATE, UPDATE".
func (m opsMismatch) listed() string {
	var parts []string
	for _, v := range m.versions {
		parts = append(parts, v.version+": "+strings.Join(v.ops, ", "))
	}
	return strings.Join(parts, "; ")
}

// note says what plugin.cue declares for m and what to check.
func (m opsMismatch) note() string {
	handler := map[string]string{"mutation": "mutator", "validation": "validator"}[m.hook]
	s := fmt.Sprintf("`%s` lists different %s operations in its versions (%s). v3 declares one operations list for a kind's %s, "+
		"so plugin.cue declares %s for each of these versions, and the plugin's %s is also called for the operations its version did not list. "+
		"Check that it accepts them", m.kind, m.hook, m.listed(), m.hook, strings.Join(m.union, ", "), handler)
	if m.hook == "validation" {
		s += ", or declare a validation rule for each version, with its own operations, under `hooks: validation`"
	}
	return s + "."
}
