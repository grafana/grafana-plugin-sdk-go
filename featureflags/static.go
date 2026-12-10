package featureflags

import (
	"context"

	"github.com/open-feature/go-sdk/openfeature"
)

// staticProvider evaluates the feature toggles enabled on the instance. An
// enabled toggle is true; every other flag gets the caller's default.
type staticProvider struct {
	enabled map[string]struct{}
}

var _ openfeature.FeatureProvider = staticProvider{}

// NewStaticProvider returns a provider under which the named toggles evaluate
// to true as booleans, and every other flag to the caller's default value
// with reason DEFAULT. Evaluating an enabled toggle as another type is a type
// mismatch. New uses it when no provider URL is advertised.
func NewStaticProvider(enabled ...string) openfeature.FeatureProvider {
	p := staticProvider{enabled: make(map[string]struct{}, len(enabled))}
	for _, name := range enabled {
		p.enabled[name] = struct{}{}
	}
	return p
}

func (p staticProvider) Metadata() openfeature.Metadata {
	return openfeature.Metadata{Name: "Grafana feature toggles"}
}

func (p staticProvider) Hooks() []openfeature.Hook { return nil }

func (p staticProvider) BooleanEvaluation(_ context.Context, flag string, defaultValue bool, _ openfeature.FlattenedContext) openfeature.BoolResolutionDetail {
	if _, ok := p.enabled[flag]; ok {
		return openfeature.BoolResolutionDetail{Value: true, Reason: openfeature.StaticReason, Variant: "enabled"}
	}
	return openfeature.BoolResolutionDetail{Value: defaultValue, ProviderResolutionDetail: defaultDetail()}
}

func (p staticProvider) StringEvaluation(_ context.Context, flag string, defaultValue string, _ openfeature.FlattenedContext) openfeature.StringResolutionDetail {
	return openfeature.StringResolutionDetail{Value: defaultValue, ProviderResolutionDetail: p.nonBoolean(flag)}
}

func (p staticProvider) FloatEvaluation(_ context.Context, flag string, defaultValue float64, _ openfeature.FlattenedContext) openfeature.FloatResolutionDetail {
	return openfeature.FloatResolutionDetail{Value: defaultValue, ProviderResolutionDetail: p.nonBoolean(flag)}
}

func (p staticProvider) IntEvaluation(_ context.Context, flag string, defaultValue int64, _ openfeature.FlattenedContext) openfeature.IntResolutionDetail {
	return openfeature.IntResolutionDetail{Value: defaultValue, ProviderResolutionDetail: p.nonBoolean(flag)}
}

func (p staticProvider) ObjectEvaluation(_ context.Context, flag string, defaultValue any, _ openfeature.FlattenedContext) openfeature.InterfaceResolutionDetail {
	return openfeature.InterfaceResolutionDetail{Value: defaultValue, ProviderResolutionDetail: p.nonBoolean(flag)}
}

func (p staticProvider) nonBoolean(flag string) openfeature.ProviderResolutionDetail {
	if _, ok := p.enabled[flag]; ok {
		return openfeature.ProviderResolutionDetail{
			ResolutionError: openfeature.NewTypeMismatchResolutionError("feature toggle " + flag + " is a boolean"),
			Reason:          openfeature.ErrorReason,
		}
	}
	return defaultDetail()
}

func defaultDetail() openfeature.ProviderResolutionDetail {
	return openfeature.ProviderResolutionDetail{Reason: openfeature.DefaultReason}
}
