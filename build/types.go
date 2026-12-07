package build

// Config holds the setup variables required for a build
type Config struct {
	OS                     string // GOOS
	Arch                   string // GOOS
	EnableDebug            bool
	EnableDebugMarketplace bool
	CustomVars             map[string]string
	Env                    map[string]string
	EnableCGo              bool
	RootPackagePath        string
	OutputBinaryPath       string
	PluginJSONPath         string

	// DisableJaegerRemoteSampler excludes remote sampling from the plugin binary.
	// Only use this for deployments that do not configure sampler_type=remote.
	DisableJaegerRemoteSampler bool
}

// BeforeBuildCallback hooks into the build process
type BeforeBuildCallback func(cfg Config) (Config, error)
