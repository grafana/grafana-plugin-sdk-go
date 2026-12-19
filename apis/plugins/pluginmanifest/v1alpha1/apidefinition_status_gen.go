// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type APIDefinitionstatusApplyStatusManagedResource struct {
	Kind       string `json:"kind"`
	ApiVersion string `json:"apiVersion"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
}

// NewAPIDefinitionstatusApplyStatusManagedResource creates a new APIDefinitionstatusApplyStatusManagedResource object.
func NewAPIDefinitionstatusApplyStatusManagedResource() *APIDefinitionstatusApplyStatusManagedResource {
	return &APIDefinitionstatusApplyStatusManagedResource{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionstatusApplyStatusManagedResource.
func (APIDefinitionstatusApplyStatusManagedResource) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionstatusApplyStatusManagedResource"
}

// +k8s:openapi-gen=true
type APIDefinitionstatusApplyStatus struct {
	Status APIDefinitionStatusApplyStatusStatus `json:"status"`
	// details may contain specific information (such as error message(s)) on the reason for the status
	Details *string `json:"details,omitempty"`
	// managedResources contains a list of managed resources (such as roles)
	ManagedResources []APIDefinitionstatusApplyStatusManagedResource `json:"managedResources,omitempty"`
}

// NewAPIDefinitionstatusApplyStatus creates a new APIDefinitionstatusApplyStatus object.
func NewAPIDefinitionstatusApplyStatus() *APIDefinitionstatusApplyStatus {
	return &APIDefinitionstatusApplyStatus{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionstatusApplyStatus.
func (APIDefinitionstatusApplyStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionstatusApplyStatus"
}

// +k8s:openapi-gen=true
type APIDefinitionstatusOperatorState struct {
	// lastEvaluation is the ResourceVersion last evaluated
	LastEvaluation string `json:"lastEvaluation"`
	// state describes the state of the lastEvaluation.
	// It is limited to three possible states for machine evaluation.
	State APIDefinitionStatusOperatorStateState `json:"state"`
	// descriptiveState is an optional more descriptive state field which has no requirements on format
	DescriptiveState *string `json:"descriptiveState,omitempty"`
	// details contains any extra information that is operator-specific
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewAPIDefinitionstatusOperatorState creates a new APIDefinitionstatusOperatorState object.
func NewAPIDefinitionstatusOperatorState() *APIDefinitionstatusOperatorState {
	return &APIDefinitionstatusOperatorState{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionstatusOperatorState.
func (APIDefinitionstatusOperatorState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionstatusOperatorState"
}

// +k8s:openapi-gen=true
type APIDefinitionStatus struct {
	// ObservedGeneration is the last generation which has been applied by the controller.
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`
	// operatorStates is a map of operator ID to operator state evaluations.
	// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
	OperatorStates map[string]APIDefinitionstatusOperatorState `json:"operatorStates,omitempty"`
	// Resources contains the status of each resource type created or updated in the API server
	// as a result of the AppManifest.
	Resources map[string]APIDefinitionstatusApplyStatus `json:"resources"`
	// additionalFields is reserved for future use
	AdditionalFields map[string]interface{} `json:"additionalFields,omitempty"`
}

// NewAPIDefinitionStatus creates a new APIDefinitionStatus object.
func NewAPIDefinitionStatus() *APIDefinitionStatus {
	return &APIDefinitionStatus{
		Resources: map[string]APIDefinitionstatusApplyStatus{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionStatus.
func (APIDefinitionStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionStatus"
}

// +k8s:openapi-gen=true
type APIDefinitionStatusApplyStatusStatus string

const (
	APIDefinitionStatusApplyStatusStatusSuccess APIDefinitionStatusApplyStatusStatus = "success"
	APIDefinitionStatusApplyStatusStatusFailure APIDefinitionStatusApplyStatusStatus = "failure"
)

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionStatusApplyStatusStatus.
func (APIDefinitionStatusApplyStatusStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionStatusApplyStatusStatus"
}

// +k8s:openapi-gen=true
type APIDefinitionStatusOperatorStateState string

const (
	APIDefinitionStatusOperatorStateStateSuccess    APIDefinitionStatusOperatorStateState = "success"
	APIDefinitionStatusOperatorStateStateInProgress APIDefinitionStatusOperatorStateState = "in_progress"
	APIDefinitionStatusOperatorStateStateFailed     APIDefinitionStatusOperatorStateState = "failed"
)

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionStatusOperatorStateState.
func (APIDefinitionStatusOperatorStateState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionStatusOperatorStateState"
}
