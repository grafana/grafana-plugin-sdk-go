package migrate

import (
	_ "embed"
	"go/types"
	"regexp"
	"strings"
	"sync"
)

// v3NamesFile lists the exported names of each v3 package that a rule moves a package or a
// name to: a line with the import path, then a line for each name, indented with a tab. A
// function's line adds its signature after a tab, with each type qualified by its import path.
// TestV3Names writes it.
//
//go:embed v3names.txt
var v3NamesFile string

// v3Names returns the exported names of the v3 packages that rules move to, by import path,
// with the signature of each function and "" for other names.
var v3Names = sync.OnceValue(func() map[string]map[string]string {
	out := make(map[string]map[string]string)
	var names map[string]string
	for line := range strings.Lines(v3NamesFile) {
		line = strings.TrimSuffix(line, "\n")
		if rest, ok := strings.CutPrefix(line, "\t"); ok {
			name, sig, _ := strings.Cut(rest, "\t")
			names[name] = sig
			continue
		}
		names = make(map[string]string)
		out[line] = names
	}
	return out
})

// funcSignature returns the signature of a package-level function, with each type qualified
// by its import path after qual maps it. It returns "" for other objects.
func funcSignature(obj types.Object, qual func(path string) string) string {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Signature().Recv() != nil {
		return ""
	}
	// interface{} and any are the same type: v0 writes one, v3 the other.
	return strings.ReplaceAll(types.TypeString(fn.Signature(), func(p *types.Package) string { return qual(p.Path()) }), "interface{}", "any")
}

// v3PathOf returns the import path that a package moves to in v3, or path if it does not move.
func (s *source) v3PathOf(path string) string {
	if r, ok := s.packageRule(path); ok && r.Action == ActionMove && r.To != "" {
		return r.To
	}
	return path
}

// symbolRule returns the rule for a name, such as "<path>.Type", "<path>.Type.Method" or
// "*.Method". obj is what the name refers to, or nil. A package-level name with no rule of its
// own, in a package that moves, has the rule ActionMissing if the package it moves to does not
// declare it, and ActionManual if it is a function whose signature changes.
func (s *source) symbolRule(name string, obj types.Object) (Rule, bool) {
	if r, ok := s.symbols[name]; ok {
		return r, true
	}
	slash := strings.LastIndex(name, "/")
	dot := strings.Index(name[slash+1:], ".")
	if slash < 0 || dot < 0 {
		return Rule{}, false
	}
	path, ident := name[:slash+1+dot], name[slash+2+dot:]
	if strings.Contains(ident, ".") {
		return Rule{}, false // a field or method
	}
	pr, ok := s.packageRule(path)
	if !ok || pr.Action != ActionMove {
		return Rule{}, false
	}
	names, ok := v3Names()[pr.To]
	if !ok {
		return Rule{}, false
	}
	sig, declared := names[ident]
	if !declared {
		return Rule{
			Name:   name,
			Action: ActionMissing,
			Note:   "Not in v3's `" + packageName(pr.To) + "` package. See the guide for what replaces it.",
			Guide:  pr.Guide,
		}, true
	}
	if old := funcSignature(obj, s.v3PathOf); sig != "" && old != "" && old != sig {
		return Rule{
			Name:   name,
			Action: ActionManual,
			Note:   "Its signature changes in v3: `" + shortSignature(sig) + "`.",
			Guide:  pr.Guide,
		}, true
	}
	return Rule{}, false
}

// shortSignature drops the import paths from a signature's types but their last element, so
// that func(github.com/grafana/grafana-plugin-sdk-go/v3/plugin.RunOpts) reads func(plugin.RunOpts).
func shortSignature(sig string) string {
	return importPath.ReplaceAllString(sig, "$1.")
}

// importPath matches an import path with a slash, and the dot after it.
var importPath = regexp.MustCompile(`\b[\w~-][\w.~-]*(?:/[\w.~-]+)*/([\w~-]+)\.`)
