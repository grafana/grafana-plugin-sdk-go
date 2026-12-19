package jennies

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeneratedQueryValues(t *testing.T) {
	// Execute the generated methods against the generic encoder, including JSON v2
	// omission rules, escaped names, optional values, arrays and the fallback.
	dir := t.TempDir()
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	mod := fmt.Sprintf("module querytest\n\ngo 1.27.5\n\nrequire github.com/grafana/grafana-plugin-sdk-go/v3 v3.0.0\nreplace github.com/grafana/grafana-plugin-sdk-go/v3 => %s\n", filepath.ToSlash(root))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0600))
	for name, declaration := range map[string]string{
		"Params":   "type Params struct { Name *string `json:\"name,omitempty\"`; Empty string `json:\"empty,omitempty\"`; Limit *int64 `json:\"limit,omitempty\"`; Enabled bool `json:\"enabled,omitempty\"`; Zero int `json:\"zero,omitzero\"`; Tags []string `json:\"tags,omitempty\"`; Flags []bool `json:\"flags\"`; Numbers *[]uint64 `json:\"numbers\"`; Ignored string `json:\"-\"` }",
		"Fallback": "type Fallback struct { Amount float64 `json:\"amount\"`; Data []byte `json:\"data\"` }",
	} {
		generated, err := addQueryValues([]byte("package querytest\n"+declaration), name)
		require.NoError(t, err)
		require.Equal(t, name == "Fallback", strings.Contains(string(generated), "resourceclient.QueryValues(p)"))
		require.NoError(t, os.WriteFile(filepath.Join(dir, strings.ToLower(name)+".go"), generated, 0600))
	}
	test := `package querytest
import (
 "math"
 "reflect"
 "testing"
 "github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
)
func TestEncoding(t *testing.T) {
 for _, p := range []Params{
  {},
  {Name: new(""), Limit: new(int64(0)), Tags: []string{"", "a&b"}, Flags: []bool{false, true}},
  {Name: new(string([]byte{0xff}))},
  {Tags: []string{string([]byte{0xff})}},
  {Name: new("a b\n"), Limit: new(int64(-17)), Enabled: true, Zero: 10, Numbers: new([]uint64{0, math.MaxUint64})},
 } {
  want, wantErr := resourceclient.QueryValues(p)
  got, err := p.queryValues()
  if (err == nil) != (wantErr == nil) || !reflect.DeepEqual(want, got) { t.Fatalf("got %v (%v), want %v (%v)", got, err, want, wantErr) }
 }
 for _, p := range []Fallback{{}, {Amount: 1.5, Data: []byte("hello")}, {Amount: math.NaN()}} {
  want, wantErr := resourceclient.QueryValues(p)
  got, err := p.queryValues()
  if (err == nil) != (wantErr == nil) || !reflect.DeepEqual(want, got) { t.Fatalf("got %v (%v), want %v (%v)", got, err, want, wantErr) }
 }
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "query_test.go"), []byte(test), 0600))
	cmd := exec.CommandContext(t.Context(), "go", "test", "-mod=mod", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
