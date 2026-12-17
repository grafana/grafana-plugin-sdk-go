package migrate

import (
	"fmt"
	"io"
	"strings"
)

// maxUses is how many uses of one finding the Markdown report lists.
const maxUses = 5

// WriteMarkdown writes the report for a person or an agent to read.
func (r *Report) WriteMarkdown(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Migration check: %s to v3\n\n", r.Title)
	switch r.Verdict {
	case VerdictStay:
		fmt.Fprintf(&b, "**Stay on %s.** The plugin uses what v3 does not have (see Blockers). "+
			"Port it only if it can do without them.\n", r.Title)
	case VerdictDecide:
		b.WriteString("**Port only if the app can do without what v3 does not have yet** (see What the app loses). " +
			"Otherwise stay on grafana-app-sdk.\n")
	case VerdictBlocked:
		b.WriteString("**Blocked.** Modules the plugin depends on still use grafana-app-sdk or plugin SDK v0. " +
			"They have to move to v3 first, or be replaced.\n")
	default:
		fmt.Fprintf(&b, "**Ready to port**, with %d uses to change by hand.\n", r.manualCount())
	}
	fmt.Fprintf(&b, "\nFollow the guide: %s\n", r.Guide)

	if len(r.LoadErrors) > 0 {
		b.WriteString("\n## Load errors\n\nThe packages did not all load, so this report may be incomplete.\n\n")
		for _, e := range r.LoadErrors {
			fmt.Fprintf(&b, "- %s\n", e)
		}
	}

	var blockers []Finding
	for _, f := range append(append([]Finding{}, r.Imports...), r.Symbols...) {
		if f.Action == ActionStay {
			blockers = append(blockers, f)
		}
	}
	if len(blockers) > 0 || len(r.Dependencies) > 0 {
		b.WriteString("\n## Blockers\n\n")
		for _, f := range blockers {
			fmt.Fprintf(&b, "- `%s`: %s Used at %s.\n", shortName(f.Name), f.Note, uses(f.Uses))
		}
		for _, d := range r.Dependencies {
			mod := d.Module
			if d.Version != "" {
				mod += "@" + d.Version
			}
			fmt.Fprintf(&b, "- Module `%s` imports %s. Move it to v3 first, or replace it.\n", mod, code(d.Imports))
		}
	}

	var drops []Finding
	for _, f := range append(append([]Finding{}, r.Imports...), r.Symbols...) {
		if f.Action == ActionDrop {
			drops = append(drops, f)
		}
	}
	if len(drops) > 0 {
		b.WriteString("\n## What the app loses\n\n")
		for _, f := range drops {
			fmt.Fprintf(&b, "- `%s`: %s Used at %s.\n", shortName(f.Name), f.Note, uses(f.Uses))
		}
	}

	if countListed(r.Imports) > 0 {
		b.WriteString("\n## Imports\n\n| Package | In v3 | Used at |\n| --- | --- | --- |\n")
		for _, f := range r.Imports {
			if listed(f) {
				fmt.Fprintf(&b, "| `%s` | %s | %s |\n", f.Name, what(f), uses(f.Uses))
			}
		}
	}

	if countListed(r.Symbols) > 0 {
		b.WriteString("\n## Names\n\n| Name | In v3 | Used at |\n| --- | --- | --- |\n")
		for _, f := range r.Symbols {
			if listed(f) {
				fmt.Fprintf(&b, "| `%s` | %s | %s |\n", shortName(f.Name), what(f), uses(f.Uses))
			}
		}
	}

	if len(r.Generated) > 0 {
		b.WriteString("\n## Generated files\n\nThese use the source SDK. Regenerate them with " +
			"`grafana-plugin-sdk generate` from the v3 tools module, and delete the files it no longer writes:\n\n")
		for _, f := range r.Generated {
			fmt.Fprintf(&b, "- %s\n", f)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func (r *Report) manualCount() int {
	n := 0
	for _, f := range append(append([]Finding{}, r.Imports...), r.Symbols...) {
		if f.Action != ActionMove && f.Action != ActionDrop {
			n += len(f.Uses)
		}
	}
	return n
}

// listed reports whether a finding goes in the Imports and Names tables. Blockers and
// what the app loses have their own sections.
func listed(f Finding) bool { return f.Action != ActionStay && f.Action != ActionDrop }

func countListed(fs []Finding) int {
	n := 0
	for _, f := range fs {
		if listed(f) {
			n++
		}
	}
	return n
}

// shortName drops the grafana-app-sdk module path from a name, as in resource.Kind.Read.
func shortName(name string) string {
	return strings.TrimPrefix(name, appSDKPath+"/")
}

// what says what a finding becomes in v3.
func what(f Finding) string {
	var s string
	switch f.Action {
	case ActionMove:
		s = "`" + f.To + "`"
	case ActionStay:
		s = "**Stay.** " + f.Note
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
