// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type SettingsstatusOperatorState struct {
	// lastEvaluation is the ResourceVersion last evaluated
	LastEvaluation string `json:"lastEvaluation"`
	// state describes the state of the lastEvaluation.
	// It is limited to three possible states for machine evaluation.
	State SettingsStatusOperatorStateState `json:"state"`
	// descriptiveState is an optional more descriptive state field which has no requirements on format
	DescriptiveState *string `json:"descriptiveState,omitempty"`
	// details contains any extra information that is operator-specific
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewSettingsstatusOperatorState creates a new SettingsstatusOperatorState object.
func NewSettingsstatusOperatorState() *SettingsstatusOperatorState {
	return &SettingsstatusOperatorState{}
}

// OpenAPIModelName returns the OpenAPI model name for SettingsstatusOperatorState.
func (SettingsstatusOperatorState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.SettingsstatusOperatorState"
}

// +k8s:openapi-gen=true
type SettingsStatus struct {
	// operatorStates is a map of operator ID to operator state evaluations.
	// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
	OperatorStates map[string]SettingsstatusOperatorState `json:"operatorStates,omitempty"`
	// additionalFields is reserved for future use
	AdditionalFields map[string]interface{} `json:"additionalFields,omitempty"`
}

// NewSettingsStatus creates a new SettingsStatus object.
func NewSettingsStatus() *SettingsStatus {
	return &SettingsStatus{}
}

// OpenAPIModelName returns the OpenAPI model name for SettingsStatus.
func (SettingsStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.SettingsStatus"
}

// +k8s:openapi-gen=true
type SettingsStatusOperatorStateState string

const (
	SettingsStatusOperatorStateStateSuccess    SettingsStatusOperatorStateState = "success"
	SettingsStatusOperatorStateStateInProgress SettingsStatusOperatorStateState = "in_progress"
	SettingsStatusOperatorStateStateFailed     SettingsStatusOperatorStateState = "failed"
)

// OpenAPIModelName returns the OpenAPI model name for SettingsStatusOperatorStateState.
func (SettingsStatusOperatorStateState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.SettingsStatusOperatorStateState"
}
