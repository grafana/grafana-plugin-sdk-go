package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/format"
	cuetoken "cuelang.org/go/cue/token"
)

// Emit the type alongside LocalPluginManifest so removing plugin.config also
// removes the type on the next generation. Only the generator depends on CUE.
type pluginConfigGo struct {
	fields, checks bytes.Buffer
	usesTime       bool
}

func generatePluginConfig(v cue.Value) (*pluginConfigGo, error) {
	g := &pluginConfigGo{}
	if !v.Exists() {
		return g, nil
	}
	g.fields.WriteString("\n// Config holds the plugin's process settings.\ntype Config struct {\n")
	if err := g.section(v, "cfg"); err != nil {
		return nil, err
	}
	g.fields.WriteString("}\n")
	return g, nil
}

func (g *pluginConfigGo) writeTo(out *bytes.Buffer) {
	out.Write(g.fields.Bytes())
	if g.checks.Len() > 0 {
		out.WriteString("\n// Validate checks the declared configuration bounds.\nfunc (cfg Config) Validate() error {\n")
		out.Write(g.checks.Bytes())
		out.WriteString("return nil\n}\n")
	}
}

func (g *pluginConfigGo) section(v cue.Value, path string) error {
	if v.IncompleteKind() != cue.StructKind {
		return fmt.Errorf("%s must be a struct", v.Path())
	}
	if v.LookupPath(cue.MakePath(cue.AnyString)).Exists() {
		return fmt.Errorf("%s: expected named fields, found a map", v.Path())
	}
	iter, err := v.Fields(cue.Optional(true))
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for iter.Next() {
		key := iter.Selector().Unquoted()
		field := iter.Value()
		if key == "" || !token.IsIdentifier(key) {
			return fmt.Errorf("%s: expected an identifier", field.Path())
		}
		name := strings.ToUpper(key[:1]) + key[1:]
		if !token.IsExported(name) || seen[name] || name == "Validate" || path == "cfg" && name == "ConfigPluginID" {
			return fmt.Errorf("%s: invalid or duplicate Go field %q", field.Path(), name)
		}
		seen[name] = true
		fmt.Fprintf(&g.fields, "%s ", name)
		target := path + "." + name
		if field.IncompleteKind() == cue.StructKind {
			if iter.IsOptional() {
				return fmt.Errorf("%s: optional sections are unsupported", field.Path())
			}
			g.fields.WriteString("struct {\n")
			if err := g.section(field, target); err != nil {
				return err
			}
			g.fields.WriteString("}\n")
			continue
		}
		legacy, err := legacyEnvVar(field)
		if err != nil {
			return fmt.Errorf("%s: %w", field.Path(), err)
		}
		if err := g.scalar(field, target, iter.IsOptional(), legacy); err != nil {
			return fmt.Errorf("%s: %w", field.Path(), err)
		}
	}
	return nil
}

// CUE wraps validators from imported packages in a file with an import
// declaration. Eval resolves aliases and definitions before we inspect it.
func configSchema(v cue.Value) (ast.Expr, bool) {
	node := v.Eval().Syntax(cue.Raw())
	if f, ok := node.(*ast.File); ok {
		if len(f.Decls) == 0 {
			return nil, false
		}
		decl, ok := f.Decls[len(f.Decls)-1].(*ast.EmbedDecl)
		if !ok {
			return nil, false
		}
		return decl.Expr, true
	}
	expr, ok := node.(ast.Expr)
	return expr, ok
}

func isDuration(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	spec, ok := pkg.Node.(*ast.ImportSpec)
	name, ident := sel.Sel.(*ast.Ident)
	return ok && spec.Path.Value == `"time"` && ident && name.Name == "Duration"
}

// Use the resolved schema to support referenced constraints. Reject expressions
// we cannot enforce in Go instead of silently dropping part of the schema.
func (g *pluginConfigGo) scalar(v cue.Value, target string, optional bool, legacy []string) error {
	kind := v.IncompleteKind()
	if kind != cue.IntKind && kind != cue.StringKind && kind != cue.BoolKind {
		return fmt.Errorf("unsupported type %s", kind)
	}
	schema, ok := configSchema(v)
	if !ok {
		return fmt.Errorf("unsupported schema")
	}
	def, hasDefault := v.Default()
	if hasDefault {
		disj, ok := schema.(*ast.BinaryExpr)
		if !ok || disj.Op != cuetoken.OR {
			return fmt.Errorf("expected a scalar default and type")
		}
		lhs, ok := disj.X.(*ast.UnaryExpr)
		if !ok || lhs.Op != cuetoken.MUL {
			return fmt.Errorf("expected one default")
		}
		schema = disj.Y
	}
	duration := isDuration(schema)
	if hasDefault && !duration {
		raw, err := format.Node(schema)
		if err != nil {
			return err
		}
		if err := v.Context().CompileBytes(raw).Unify(def).Validate(cue.Concrete(true)); err != nil {
			return fmt.Errorf("default violates the declared constraints")
		}
	}
	typ := kind.String()
	if duration {
		g.usesTime = true
		typ = "time.Duration"
	}
	var tag string
	switch {
	case hasDefault:
		text, err := configDefault(def, kind)
		if err != nil {
			return fmt.Errorf("expected a concrete %s default: %w", kind, err)
		}
		if duration {
			if _, err := time.ParseDuration(text); err != nil {
				return fmt.Errorf("invalid duration default, use Go duration syntax such as 5m")
			}
		}
		tag = "default:" + strconv.Quote(text)
	case optional:
		typ = "*" + typ
	default:
		tag = `required:"true"`
	}
	if len(legacy) > 0 {
		tag = strings.TrimSpace(tag + " legacyEnvVar:" + strconv.Quote(strings.Join(legacy, ",")))
	}
	g.fields.WriteString(typ)
	if tag != "" {
		fmt.Fprintf(&g.fields, " `%s`", strings.ReplaceAll(tag, "`", "\\x60"))
	}
	g.fields.WriteByte('\n')
	if duration {
		return nil
	}
	return g.constraint(v, schema, target, optional && !hasDefault)
}

var legacyEnvVarName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// legacyEnvVar returns the names in a field's @legacyEnvVar("NAME", ...) attribute: variables the
// plugin read the setting from before, which the SDK still reads below its own names.
func legacyEnvVar(v cue.Value) ([]string, error) {
	attr := v.Attribute("legacyEnvVar")
	if attr.Err() != nil {
		return nil, nil
	}
	names := make([]string, 0, attr.NumArgs())
	for i := range attr.NumArgs() {
		name, err := attr.String(i)
		if err != nil {
			return nil, err
		}
		if !legacyEnvVarName.MatchString(name) {
			return nil, fmt.Errorf("@legacyEnvVar: %q is not a variable name", name)
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, errors.New("@legacyEnvVar needs at least one variable name")
	}
	return names, nil
}

func configDefault(def cue.Value, kind cue.Kind) (string, error) {
	switch kind {
	case cue.StringKind:
		return def.String()
	case cue.IntKind:
		n, err := def.Int64()
		return strconv.FormatInt(n, 10), err
	default:
		b, err := def.Bool()
		return strconv.FormatBool(b), err
	}
}

func (g *pluginConfigGo) constraint(v cue.Value, expr ast.Expr, target string, pointer bool) error {
	switch x := expr.(type) {
	case *ast.Ident:
		if x.Name == v.IncompleteKind().String() {
			return nil
		}
	case *ast.BinaryExpr:
		if x.Op == cuetoken.AND {
			if err := g.constraint(v, x.X, target, pointer); err != nil {
				return err
			}
			return g.constraint(v, x.Y, target, pointer)
		}
	case *ast.UnaryExpr:
		switch x.Op {
		case cuetoken.GEQ, cuetoken.GTR, cuetoken.LEQ, cuetoken.LSS:
			raw, err := format.Node(x.X)
			if err != nil {
				return err
			}
			bound, err := v.Context().CompileBytes(raw).Int64()
			if err != nil || v.IncompleteKind() != cue.IntKind {
				return fmt.Errorf("expected an integer bound")
			}
			guard := ""
			if pointer {
				guard = target + " != nil && "
				target = "*" + target
			}
			msg := fmt.Sprintf("%s must be %s %d", v.Path(), x.Op, bound)
			inverse := map[cuetoken.Token]string{cuetoken.GEQ: "<", cuetoken.GTR: "<=", cuetoken.LEQ: ">", cuetoken.LSS: ">="}
			fmt.Fprintf(&g.checks, "if %s%s %s %d { return errors.New(%q) }\n", guard, target, inverse[x.Op], bound, msg)
			return nil
		}
	}
	return fmt.Errorf("unsupported constraint on %s", v.IncompleteKind())
}
