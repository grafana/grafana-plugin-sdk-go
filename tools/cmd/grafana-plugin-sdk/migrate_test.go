package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestMigrateFrom checks that migrate needs --from, and names the guide for sources it cannot
// port yet.
func TestMigrateFrom(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, `required flag(s) "from" not set`},
		{[]string{"--from", "v2"}, `unknown --from "v2"`},
		{[]string{"--from", "v3"}, "grafana-plugin-sdk fix"},
		{[]string{"--from", "v0"}, "from-plugin-sdk-v0.md"},
		{[]string{"--from", "app-sdk", "--json"}, "--json needs --check"},
	} {
		cmd := newMigrateCmd()
		cmd.SetArgs(tc.args)
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("migrate %v: got %v, want an error containing %q", tc.args, err, tc.want)
		}
	}
}
