package cmdflag

import (
	"flag"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBool(t *testing.T) {
	t.Run("defines the flag", func(t *testing.T) {
		v := Bool("cmdflag-test-new", "a new flag")
		require.NotNil(t, flag.Lookup("cmdflag-test-new"))
		require.False(t, v())
		require.NoError(t, flag.Set("cmdflag-test-new", "true"))
		require.True(t, v())
	})

	t.Run("reads a flag that is already defined", func(t *testing.T) {
		defined := flag.Bool("cmdflag-test-defined", false, "defined first, as plugin SDK v0 does")
		v := Bool("cmdflag-test-defined", "defined again")
		require.False(t, v())
		require.NoError(t, flag.Set("cmdflag-test-defined", "true"))
		require.True(t, v())
		require.True(t, *defined)
	})

	t.Run("a flag that is not a bool is false", func(t *testing.T) {
		flag.String("cmdflag-test-string", "true", "not a bool")
		require.False(t, Bool("cmdflag-test-string", "defined again")())
	})
}
