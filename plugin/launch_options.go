package plugin

import "slices"

// LaunchOption selects how Run or RunOpts.Run starts a configured plugin.
// Without WithTargets, Run resolves plugin.target (GF_APP_TARGET), defaulting to all.
type LaunchOption func(*launchOptions)

type launchOptions struct {
	targets    []string
	targetsSet bool
}

// WithTargets selects runnable names or TargetAll/TargetNone for this launch,
// overriding plugin.target and GF_APP_TARGET. No names selects all declared work. If supplied more
// than once, the last WithTargets wins. The names are copied when the option is created.
func WithTargets(names ...string) LaunchOption {
	targets := slices.Clone(names)
	return func(options *launchOptions) {
		options.targets = targets
		options.targetsSet = true
	}
}
