package plugin

import (
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"sync"

	"github.com/grafana/grafana-plugin-sdk-go/v3/buildinfo"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/cmdflag"
)

var (
	buildInfoMode func() bool
	versionMode   func() bool
	checkMode     func() bool
	defaultsMode  func() bool
	configFile    func() string

	// registerInfoFlags adds information and configuration flags when
	// the plugin is served, not when the package is imported, so hosts that
	// import the package for its types keep their own flags.
	registerInfoFlags = sync.OnceFunc(func() {
		configFile = configFlag(flag.CommandLine)
		checkMode = cmdflag.Bool("config-check", "validate configuration and exit")
		defaultsMode = cmdflag.Bool("config-defaults", "print the configuration template and exit")
		buildInfoMode = cmdflag.Bool("buildinfo", "print build info and exit")
		versionMode = cmdflag.Bool("version", "print version and exit")
	})
)

// configFlag adds -config to flags and returns its value. A program that defines -config
// itself keeps it, and the SDK then reads no configuration file.
func configFlag(flags *flag.FlagSet) func() string {
	if flags.Lookup("config") != nil {
		return func() string { return "" }
	}
	path := flags.String("config", "", "path to a plugin or shared Grafana INI file")
	return func() string { return *path }
}

// infoModeEnabled reports whether the plugin was started with -buildinfo or -version.
func infoModeEnabled() bool {
	registerInfoFlags()
	if !flag.Parsed() {
		flag.Parse()
	}
	return buildInfoMode() || versionMode()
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
	if versionMode() {
		fmt.Println(bi.Version)
	} else {
		fmt.Println(string(bib))
	}
	return nil
}
