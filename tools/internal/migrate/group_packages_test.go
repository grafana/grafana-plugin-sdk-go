package migrate

import "testing"

func TestGroupPackagesRename(t *testing.T) {
	const (
		old    = "example.com/todo/pkg/generated/todo/v2"
		routes = "example.com/todo/pkg/generated/exampletodoapp/v2"
		to     = "example.com/todo/pkg/generated/exampletodoapp_ext_grafana_app/v2"
	)
	g := &groupPackages{
		moved: map[string]string{old: to, routes: to},
		kinds: map[string]string{old: "Todo"},
		names: map[string]map[string]bool{to: {
			"Todo": true, "TodoSpec": true, "NewTodoSpec": true, "TodoKind": true, "TodoSpecStatusPending": true,
			"NewTodoClientFromRegistry": true, "GroupVersion": true, "CreateReportRequest": true,
		}},
	}
	for _, c := range []struct {
		pkg, name, want string
		written         bool
	}{
		{old, "Todo", "Todo", true},
		{old, "Spec", "TodoSpec", true},
		{old, "NewSpec", "NewTodoSpec", true},
		{old, "SpecStatusPending", "TodoSpecStatusPending", true},
		{old, "Kind", "TodoKind", true},
		{old, "Schema", "TodoKind", true},
		{old, "NewTodoClientFromRegistry", "NewTodoClientFromRegistry", true},
		{old, "GroupVersion", "GroupVersion", true},
		{old, "JSONCodec", "JSONCodec", false},
		{old, "StatusOperatorState", "StatusOperatorState", false},
		{routes, "CreateReportRequest", "CreateReportRequest", true},
		{"example.com/todo/pkg/other", "Spec", "Spec", true},
	} {
		got, written := g.rename(c.pkg, c.name)
		if got != c.want || written != c.written {
			t.Errorf("rename(%s, %s) = %s, %v; want %s, %v", c.pkg, c.name, got, written, c.want, c.written)
		}
	}
}
