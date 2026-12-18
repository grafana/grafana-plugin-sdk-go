// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type WidgetstatusOperatorState struct {
	// lastEvaluation is the ResourceVersion last evaluated
	LastEvaluation string `json:"lastEvaluation"`
	// state describes the state of the lastEvaluation.
	// It is limited to three possible states for machine evaluation.
	State WidgetStatusOperatorStateState `json:"state"`
	// descriptiveState is an optional more descriptive state field which has no requirements on format
	DescriptiveState *string `json:"descriptiveState,omitempty"`
	// details contains any extra information that is operator-specific
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewWidgetstatusOperatorState creates a new WidgetstatusOperatorState object.
func NewWidgetstatusOperatorState() *WidgetstatusOperatorState {
	return &WidgetstatusOperatorState{}
}

// OpenAPIModelName returns the OpenAPI model name for WidgetstatusOperatorState.
func (WidgetstatusOperatorState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetstatusOperatorState"
}

// +k8s:openapi-gen=true
type WidgetStatus struct {
	// observedGeneration is the generation the app last saw.
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`
	// operatorStates is a map of operator ID to operator state evaluations.
	// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
	OperatorStates map[string]WidgetstatusOperatorState `json:"operatorStates,omitempty"`
	// additionalFields is reserved for future use
	AdditionalFields map[string]interface{} `json:"additionalFields,omitempty"`
}

// NewWidgetStatus creates a new WidgetStatus object.
func NewWidgetStatus() *WidgetStatus {
	return &WidgetStatus{}
}

// OpenAPIModelName returns the OpenAPI model name for WidgetStatus.
func (WidgetStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetStatus"
}

// +k8s:openapi-gen=true
type WidgetStatusOperatorStateState string

const (
	WidgetStatusOperatorStateStateSuccess    WidgetStatusOperatorStateState = "success"
	WidgetStatusOperatorStateStateInProgress WidgetStatusOperatorStateState = "in_progress"
	WidgetStatusOperatorStateStateFailed     WidgetStatusOperatorStateState = "failed"
)

// OpenAPIModelName returns the OpenAPI model name for WidgetStatusOperatorStateState.
func (WidgetStatusOperatorStateState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetStatusOperatorStateState"
}
