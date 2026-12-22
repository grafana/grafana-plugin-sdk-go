package migrate

import (
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

// maxUses is how many uses of one finding the Markdown report lists.
const maxUses = 5

// WriteMarkdown writes the report for a person or an agent to read.
func (r *Report) WriteMarkdown(w io.Writer) error {
	var b strings.Builder
	r.writeVerdict(&b)
	r.writeBlockers(&b)
	r.writeTables(&b)
	r.writeGenerated(&b)
	_, err := io.WriteString(w, b.String())
	return err
}

// sdkOf names the SDK of the findings with action a: grafana-app-sdk if any is app-sdk's,
// otherwise plugin SDK v0.
func (r *Report) sdkOf(a Action) string {
	for _, f := range slices.Concat(r.Imports, r.Symbols) {
		if f.Action == a && isAppSDK(f.Name) {
			return "grafana-app-sdk"
		}
	}
	return "plugin SDK v0"
}

func (r *Report) writeVerdict(b *strings.Builder) {
	fmt.Fprintf(b, "# Migration check: %s to v3\n\n", r.Title)
	switch r.Verdict {
	case VerdictStay:
		fmt.Fprintf(b, "**Stay on %s.** The plugin uses what v3 does not have (see Blockers). "+
			"Port it only if it can do without them.\n", r.sdkOf(ActionStay))
	case VerdictDecide:
		b.WriteString("**Port only if the plugin can do without what v3 does not have yet** (see What the plugin loses).")
		if r.sdkOf(ActionDrop) == "grafana-app-sdk" {
			b.WriteString(" Alternatively retain the configured app-sdk watcher runner with `appadapter.Runnable` in `RunOpts.Runnables`; that compatibility path keeps app-sdk dependencies.")
		}
		b.WriteString("\n")
	case VerdictBlocked:
		b.WriteString("**Blocked** (see Blockers).")
		if r.hasAction(ActionBlocked) {
			b.WriteString(" The plugin uses what v3 does not support yet: it can move once v3 does.")
		}
		if slices.ContainsFunc(r.Dependencies, func(d Dependency) bool { return d.Replace == "" }) {
			b.WriteString(" Modules the plugin depends on still use grafana-app-sdk or plugin SDK v0, and have to move to v3 first.")
		}
		b.WriteString("\n")
	default:
		b.WriteString("**Ready to port.**\n")
	}
	switch {
	case r.NoCUE:
		b.WriteString("\nThe plugin has no Go module and no CUE sources: only the APIs its plugin.json declares move, " +
			"to plugin.api.json (see Project files).\n")
	case r.NoGoModule:
		b.WriteString("\nThe app has no Go module: only its CUE sources and build scripts move. Generate with " +
			"`go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> generate --source kinds`.\n")
	}
	fmt.Fprintf(b, "\nFollow the guide: %s\n", r.Guide)
	fmt.Fprintf(b, "\nIn all: %s with a one-to-one replacement, %s to change by hand, and %s to regenerate.\n",
		plural(r.moveCount(), "use"), plural(r.manualCount(), "use"), plural(len(r.generatedDirs()), "generated package"))

	if len(r.LoadErrors) > 0 {
		b.WriteString("\n## Load errors\n\nThe packages did not all load, so this report may be incomplete.\n\n")
		for _, e := range r.LoadErrors {
			fmt.Fprintf(b, "- %s\n", e)
		}
	}
}

// writeBlockers writes what decides whether the plugin can move: blockers, modules to
// replace and what the app loses.
func (r *Report) writeBlockers(b *strings.Builder) {
	var blockers, drops []Finding
	for _, f := range slices.Concat(r.Imports, r.Symbols) {
		switch f.Action {
		case ActionStay, ActionBlocked:
			blockers = append(blockers, f)
		case ActionDrop:
			drops = append(drops, f)
		}
	}
	var blocking, replace []Dependency
	for _, d := range r.Dependencies {
		if d.Replace == "" {
			blocking = append(blocking, d)
		} else {
			replace = append(replace, d)
		}
	}
	if len(blockers) > 0 || len(blocking) > 0 {
		b.WriteString("\n## Blockers\n\n")
		for _, f := range blockers {
			fmt.Fprintf(b, "- %s: %s Used at %s.\n", shortName(f.Name), f.Note, uses(f.Uses))
		}
		for _, d := range blocking {
			fmt.Fprintf(b, "- Module `%s` imports %s. Move it to v3 first, or replace it.", d.versioned(), code(d.Imports))
			if len(d.UsedAt) > 0 {
				fmt.Fprintf(b, " Used at %s.", uses(d.UsedAt))
			}
			b.WriteString("\n")
		}
	}
	if len(replace) > 0 {
		b.WriteString("\n## Modules to replace\n\nThese modules import grafana-app-sdk or plugin SDK v0, " +
			"and only the plugin imports them, so the plugin can do without them.\n\n")
		for _, d := range replace {
			fmt.Fprintf(b, "- `%s`: %s Used at %s.\n", d.versioned(), d.Replace, uses(d.UsedAt))
		}
	}
	if len(drops) > 0 {
		b.WriteString("\n## What the plugin loses\n\n")
		for _, f := range drops {
			fmt.Fprintf(b, "- %s: %s Used at %s.\n", shortName(f.Name), f.Note, uses(f.Uses))
		}
	}
}

// writeTables writes the imports, names and project files to change.
func (r *Report) writeTables(b *strings.Builder) {
	table := func(title, header string, fs []Finding, name func(Finding) string) {
		if countListed(fs) == 0 {
			return
		}
		fmt.Fprintf(b, "\n## %s\n\n| %s | In v3 | Used at |\n| --- | --- | --- |\n", title, header)
		for _, f := range fs {
			if listed(f) {
				fmt.Fprintf(b, "| %s | %s | %s |\n", name(f), what(f), uses(f.Uses))
			}
		}
	}
	table("Imports", "Package", r.Imports, func(f Finding) string { return "`" + f.Name + "`" })
	table("Names", "Name", r.Symbols, func(f Finding) string { return shortName(f.Name) })
	table("Project files", "File", r.Project, func(f Finding) string { return f.Name })
}

// writeGenerated writes the generated packages to regenerate and the files to delete.
func (r *Report) writeGenerated(b *strings.Builder) {
	if len(r.Generated)+len(r.Copied)+len(r.Stale) == 0 {
		return
	}
	b.WriteString("\n## Generated code\n")
	list := func(intro string, items []string) {
		if len(items) == 0 {
			return
		}
		b.WriteString("\n" + intro + "\n\n")
		for _, item := range items {
			fmt.Fprintf(b, "- %s\n", item)
		}
	}
	list("Regenerate these packages with `go tool grafana-plugin-sdk generate --source kinds`, after the codegen "+
		"config changes above. Their uses of the source SDK are not listed.", dirs(r.Generated))
	list("These packages are generated from kinds the plugin does not define: they are outside the codegen config's "+
		"`goGenPath`. A plugin generates code only for the kinds it hosts: delete them, and until the hosting app "+
		"publishes a shared client, call those APIs with `resourceclient.NewSchemalessClient` and `resource.UntypedObject`. "+
		"Their uses of the source SDK are not listed.", dirs(r.Copied))
	list("Delete these files after regenerating: v3 codegen does not write them. It writes `constants_gen.go` and "+
		"`<app>_manifest_gen.go` in place of `constants.go` and `<app>_manifest.go`, and no codecs or "+
		"`types.metadata.gen.ts`.", r.Stale)
}

// manualCount is the number of uses to change by hand: in the code, the project files and the
// imports of modules to replace.
func (r *Report) manualCount() int {
	n := 0
	for _, f := range slices.Concat(r.Imports, r.Symbols, r.Project) {
		if f.Action != ActionMove && f.Action != ActionRewrite && f.Action != ActionDrop && f.Action != ActionStay && f.Action != ActionBlocked && f.Action != ActionKeep {
			n += len(f.Uses)
		}
	}
	for _, d := range r.Dependencies {
		if d.Replace != "" {
			n += len(d.UsedAt)
		}
	}
	return n
}

// moveCount is the number of uses with a one-to-one replacement: a new import path or name,
// or a rewritten expression.
func (r *Report) moveCount() int {
	n := 0
	for _, f := range slices.Concat(r.Imports, r.Symbols) {
		if f.Action == ActionMove || f.Action == ActionRewrite {
			n += len(f.Uses)
		}
	}
	return n
}

// generatedDirs are the packages to regenerate.
func (r *Report) generatedDirs() []string { return dirs(slices.Concat(r.Generated, r.Copied)) }

// dirs returns the sorted directories of files.
func dirs(files []string) []string {
	var ds []string
	for _, f := range files {
		if d := path.Dir(f); !slices.Contains(ds, d) {
			ds = append(ds, d)
		}
	}
	slices.Sort(ds)
	return ds
}

func (d Dependency) versioned() string {
	if d.Version == "" {
		return d.Module
	}
	return d.Module + "@" + d.Version
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// listed reports whether a finding goes in the Imports and Names tables. Blockers and
// what the app loses have their own sections.
func listed(f Finding) bool {
	return f.Action != ActionStay && f.Action != ActionBlocked && f.Action != ActionDrop
}

// hasAction reports whether a finding of the plugin's code has action a.
func (r *Report) hasAction(a Action) bool {
	return slices.ContainsFunc(slices.Concat(r.Imports, r.Symbols), func(f Finding) bool { return f.Action == a })
}

func countListed(fs []Finding) int {
	n := 0
	for _, f := range fs {
		if listed(f) {
			n++
		}
	}
	return n
}

// shortName formats a name as Markdown code without the SDK's module path, as in
// `resource.Kind.Read`, and says what "*.Method" means.
func shortName(name string) string {
	if strings.HasPrefix(name, "`") {
		return name // already short, as a note's names are
	}
	if expr, ok := strings.CutPrefix(name, "*."); ok {
		return "`obj." + expr + "`"
	}
	if rest, ok := strings.CutPrefix(name, appSDKPath+"/"); ok {
		return "`" + rest + "`"
	}
	if rest, ok := strings.CutPrefix(name, v0Path+"/"); ok && !strings.HasPrefix(rest, "v3/") {
		return "`" + rest + "` (v0)"
	}
	return "`" + name + "`"
}

// what says what a finding becomes in v3.
func what(f Finding) string {
	var s string
	switch f.Action {
	case ActionMove, ActionRewrite:
		s = "`" + f.To + "`"
	case ActionStay:
		s = "**Stay.** " + f.Note
	case ActionKeep:
		s = "**Fallback: stays on app-sdk.** " + f.Note
	case ActionBlocked:
		s = "**Blocked.** " + f.Note
	case ActionDrop:
		s = "**Lost.** " + f.Note
	case ActionMissing:
		s = "**Not in v3.** " + f.Note
	case ActionUnmapped:
		s = "**Unknown.** " + f.Note
	default:
		s = f.Note
	}
	if f.Guide != "" {
		s += " ([guide](" + f.Guide + "))"
	}
	return strings.ReplaceAll(s, "|", `\|`)
}

func uses(ps []Pos) string {
	var parts []string
	for i, p := range ps {
		if i == maxUses {
			parts = append(parts, fmt.Sprintf("and %d more", len(ps)-maxUses))
			break
		}
		parts = append(parts, p.String())
	}
	return strings.Join(parts, ", ")
}

func code(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = "`" + n + "`"
	}
	return strings.Join(quoted, ", ")
}
