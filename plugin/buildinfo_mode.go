package plugin

import (
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"sync"

	"github.com/grafana/grafana-plugin-sdk-go/v3/buildinfo"
)

var (
	buildInfoMode *bool
	versionMode   *bool

	// registerInfoFlags adds -buildinfo and -version to the command line when
	// the plugin is served, not when the package is imported, so hosts that
	// import the package for its types keep their own flags.
	registerInfoFlags = sync.OnceFunc(func() {
		buildInfoMode = flag.Bool("buildinfo", false, "print build info and exit")
		versionMode = flag.Bool("version", false, "print version and exit")
	})
)

// infoModeEnabled reports whether the plugin was started with -buildinfo or -version.
func infoModeEnabled() bool {
	registerInfoFlags()
	if !flag.Parsed() {
		flag.Parse()
	}
	return *buildInfoMode || *versionMode
}

// runInfoMode prints the build info as JSON (-buildinfo) or just the version (-version).
func runInfoMode() error {
	if !infoModeEnabled() {
		return errors.New("build info mode not enabled")
	}
	bi, err := buildinfo.GetBuildInfo()
	if err != nil {
		return fmt.Errorf("get build info: %w", err)
	}
	bib, err := json.Marshal(bi)
	if err != nil {
		return fmt.Errorf("marshal build info: %w", err)
	}
	if *versionMode {
		fmt.Println(bi.Version)
	} else {
		fmt.Println(string(bib))
	}
	return nil
}
