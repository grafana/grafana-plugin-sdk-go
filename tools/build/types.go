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
	// AppManifestFiles are additional APIs used only when creating a missing plugin.api.json.
	AppManifestFiles []string
	// KindsPath is the directory with the plugin's kinds that the generate target generates
	// code from. The default is "kinds".
	KindsPath string
}

// BeforeBuildCallback hooks into the build process
type BeforeBuildCallback func(cfg Config) (Config, error)
