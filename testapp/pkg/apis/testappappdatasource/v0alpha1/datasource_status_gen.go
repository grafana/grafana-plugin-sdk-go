// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v0alpha1

// +k8s:openapi-gen=true
type DataSourcestatusOperatorState struct {
	// lastEvaluation is the ResourceVersion last evaluated
	LastEvaluation string `json:"lastEvaluation"`
	// state describes the state of the lastEvaluation.
	// It is limited to three possible states for machine evaluation.
	State DataSourceStatusOperatorStateState `json:"state"`
	// descriptiveState is an optional more descriptive state field which has no requirements on format
	DescriptiveState *string `json:"descriptiveState,omitempty"`
	// details contains any extra information that is operator-specific
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewDataSourcestatusOperatorState creates a new DataSourcestatusOperatorState object.
func NewDataSourcestatusOperatorState() *DataSourcestatusOperatorState {
	return &DataSourcestatusOperatorState{}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourcestatusOperatorState.
func (DataSourcestatusOperatorState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappappdatasource.v0alpha1.DataSourcestatusOperatorState"
}

// +k8s:openapi-gen=true
type DataSourceStatus struct {
	// operatorStates is a map of operator ID to operator state evaluations.
	// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
	OperatorStates map[string]DataSourcestatusOperatorState `json:"operatorStates,omitempty"`
	// additionalFields is reserved for future use
	AdditionalFields map[string]interface{} `json:"additionalFields,omitempty"`
}

// NewDataSourceStatus creates a new DataSourceStatus object.
func NewDataSourceStatus() *DataSourceStatus {
	return &DataSourceStatus{}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceStatus.
func (DataSourceStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappappdatasource.v0alpha1.DataSourceStatus"
}

// +k8s:openapi-gen=true
type DataSourceStatusOperatorStateState string

const (
	DataSourceStatusOperatorStateStateSuccess    DataSourceStatusOperatorStateState = "success"
	DataSourceStatusOperatorStateStateInProgress DataSourceStatusOperatorStateState = "in_progress"
	DataSourceStatusOperatorStateStateFailed     DataSourceStatusOperatorStateState = "failed"
)

// OpenAPIModelName returns the OpenAPI model name for DataSourceStatusOperatorStateState.
func (DataSourceStatusOperatorStateState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappappdatasource.v0alpha1.DataSourceStatusOperatorStateState"
}
