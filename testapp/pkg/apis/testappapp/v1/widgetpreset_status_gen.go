// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type WidgetPresetstatusOperatorState struct {
	// lastEvaluation is the ResourceVersion last evaluated
	LastEvaluation string `json:"lastEvaluation"`
	// state describes the state of the lastEvaluation.
	// It is limited to three possible states for machine evaluation.
	State WidgetPresetStatusOperatorStateState `json:"state"`
	// descriptiveState is an optional more descriptive state field which has no requirements on format
	DescriptiveState *string `json:"descriptiveState,omitempty"`
	// details contains any extra information that is operator-specific
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewWidgetPresetstatusOperatorState creates a new WidgetPresetstatusOperatorState object.
func NewWidgetPresetstatusOperatorState() *WidgetPresetstatusOperatorState {
	return &WidgetPresetstatusOperatorState{}
}

// OpenAPIModelName returns the OpenAPI model name for WidgetPresetstatusOperatorState.
func (WidgetPresetstatusOperatorState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetPresetstatusOperatorState"
}

// +k8s:openapi-gen=true
type WidgetPresetStatus struct {
	// operatorStates is a map of operator ID to operator state evaluations.
	// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
	OperatorStates map[string]WidgetPresetstatusOperatorState `json:"operatorStates,omitempty"`
	// additionalFields is reserved for future use
	AdditionalFields map[string]interface{} `json:"additionalFields,omitempty"`
}

// NewWidgetPresetStatus creates a new WidgetPresetStatus object.
func NewWidgetPresetStatus() *WidgetPresetStatus {
	return &WidgetPresetStatus{}
}

// OpenAPIModelName returns the OpenAPI model name for WidgetPresetStatus.
func (WidgetPresetStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetPresetStatus"
}

// +k8s:openapi-gen=true
type WidgetPresetStatusOperatorStateState string

const (
	WidgetPresetStatusOperatorStateStateSuccess    WidgetPresetStatusOperatorStateState = "success"
	WidgetPresetStatusOperatorStateStateInProgress WidgetPresetStatusOperatorStateState = "in_progress"
	WidgetPresetStatusOperatorStateStateFailed     WidgetPresetStatusOperatorStateState = "failed"
)

// OpenAPIModelName returns the OpenAPI model name for WidgetPresetStatusOperatorStateState.
func (WidgetPresetStatusOperatorStateState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetPresetStatusOperatorStateState"
}
