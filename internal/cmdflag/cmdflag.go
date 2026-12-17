// Package cmdflag defines the command-line flags a plugin process reads.
package cmdflag

import "flag"

// Bool defines a bool flag on flag.CommandLine, and returns a function that reports its
// value. If the flag is already defined, Bool reads that one instead. Plugin SDK v0 defines
// -buildinfo, -version and -standalone when its packages are initialized, so a binary that
// links both SDKs would otherwise panic.
func Bool(name, usage string) func() bool {
	f := flag.Lookup(name)
	if f == nil {
		v := flag.Bool(name, false, usage)
		return func() bool { return *v }
	}
	return func() bool {
		g, ok := f.Value.(flag.Getter)
		if !ok {
			return false
		}
		v, _ := g.Get().(bool)
		return v
	}
}
