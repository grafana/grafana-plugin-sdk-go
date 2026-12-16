package plugin

import (
	"flag"
	"testing"

	"github.com/stretchr/testify/require"
)

// flagsAtInit records the SDK's flags after package initialization, before any
// test serves a plugin.
var flagsAtInit = map[string]bool{
	"standalone": flag.Lookup("standalone") != nil,
	"buildinfo":  flag.Lookup("buildinfo") != nil,
	"version":    flag.Lookup("version") != nil,
}

// Importing the package must not add flags: a host such as Grafana imports it
// for its types and has flags of its own.
func TestImportAddsNoFlags(t *testing.T) {
	for name, defined := range flagsAtInit {
		require.False(t, defined, "-%s is defined at init", name)
	}
}
