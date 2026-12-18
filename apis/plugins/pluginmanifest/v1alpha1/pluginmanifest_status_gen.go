// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type PluginManifeststatusOperatorState struct {
	// lastEvaluation is the ResourceVersion last evaluated
	LastEvaluation string `json:"lastEvaluation"`
	// state describes the state of the lastEvaluation.
	// It is limited to three possible states for machine evaluation.
	State PluginManifestStatusOperatorStateState `json:"state"`
	// descriptiveState is an optional more descriptive state field which has no requirements on format
	DescriptiveState *string `json:"descriptiveState,omitempty"`
	// details contains any extra information that is operator-specific
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewPluginManifeststatusOperatorState creates a new PluginManifeststatusOperatorState object.
func NewPluginManifeststatusOperatorState() *PluginManifeststatusOperatorState {
	return &PluginManifeststatusOperatorState{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifeststatusOperatorState.
func (PluginManifeststatusOperatorState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.PluginManifeststatusOperatorState"
}

// +k8s:openapi-gen=true
type PluginManifestStatus struct {
	// operatorStates is a map of operator ID to operator state evaluations.
	// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
	OperatorStates map[string]PluginManifeststatusOperatorState `json:"operatorStates,omitempty"`
	// additionalFields is reserved for future use
	AdditionalFields map[string]interface{} `json:"additionalFields,omitempty"`
}

// NewPluginManifestStatus creates a new PluginManifestStatus object.
func NewPluginManifestStatus() *PluginManifestStatus {
	return &PluginManifestStatus{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestStatus.
func (PluginManifestStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.PluginManifestStatus"
}

// +k8s:openapi-gen=true
type PluginManifestStatusOperatorStateState string

const (
	PluginManifestStatusOperatorStateStateSuccess    PluginManifestStatusOperatorStateState = "success"
	PluginManifestStatusOperatorStateStateInProgress PluginManifestStatusOperatorStateState = "in_progress"
	PluginManifestStatusOperatorStateStateFailed     PluginManifestStatusOperatorStateState = "failed"
)

// OpenAPIModelName returns the OpenAPI model name for PluginManifestStatusOperatorStateState.
func (PluginManifestStatusOperatorStateState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.PluginManifestStatusOperatorStateState"
}
