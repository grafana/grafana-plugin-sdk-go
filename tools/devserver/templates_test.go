package devserver

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRender(t *testing.T) {
	r := renderer{environ: func() []string {
		return []string{"API_KEY=s3cr\"et", "USER_NAME=alice", "EMPTY=", "WITH_EQUALS=a=b"}
	}}
	for _, tt := range []struct {
		name, in, want string
	}{
		{"no templates, kept as written", `{"a": 1, "b": "x"}`, `{"a": 1, "b": "x"}`},
		{"field", `{"key": "${{ .Env.API_KEY }}"}`, `{"key":"s3cr\"et"}`},
		{"env with backquotes", "{\"user\": \"${{ env `USER_NAME` }}\"}", `{"user":"alice"}`},
		{"env with escaped quotes", `{"user": "${{ env \"USER_NAME\" }}"}`, `{"user":"alice"}`},
		{"default", "{\"x\": \"${{ env `NOPE` `fallback` }}\"}", `{"x":"fallback"}`},
		{"set but empty is not the default", "{\"x\": \"${{ env `EMPTY` `fallback` }}\"}", `{"x":""}`},
		{"value with =", `{"x": "${{ .Env.WITH_EQUALS }}"}`, `{"x":"a=b"}`},
		{"base64", "{\"auth\": \"Basic ${{ base64 (printf `%s:%s` .Env.USER_NAME `pw`) }}\"}", `{"auth":"Basic YWxpY2U6cHc="}`},
		{"nested, numbers kept exactly", `{"a": [{"b": "${{ .Env.USER_NAME }}"}], "n": 12345678901234567890}`, `{"a":[{"b":"alice"}],"n":12345678901234567890}`},
		{"other braces left alone", `{"legend": "{{instance}}", "q": "${var}", "u": "${{ .Env.USER_NAME }}"}`, `{"legend":"{{instance}}","q":"${var}","u":"alice"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := r.render(jsontext.Value(tt.in))
			require.NoError(t, err)
			require.Equal(t, tt.want, string(got))
		})
	}

	t.Run("errors", func(t *testing.T) {
		for in, want := range map[string]string{
			`{"a": {"b": "${{ .Env.NOPE }}"}}`: `template at "/a/b": the environment variable NOPE is not set`,
			"{\"a\": \"${{ env `NOPE` }}\"}":   "the environment variable NOPE is not set",
			`{"a": "${{ .Env.API_KEY "}`:       "template at",
		} {
			_, err := r.render(jsontext.Value(in))
			require.ErrorContains(t, err, want, in)
		}
	})
}
