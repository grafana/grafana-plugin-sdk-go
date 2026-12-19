// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type StatusApplyStatusManagedResource struct {
	Kind       string `json:"kind"`
	ApiVersion string `json:"apiVersion"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
}

// NewStatusApplyStatusManagedResource creates a new StatusApplyStatusManagedResource object.
func NewStatusApplyStatusManagedResource() *StatusApplyStatusManagedResource {
	return &StatusApplyStatusManagedResource{}
}

// OpenAPIModelName returns the OpenAPI model name for StatusApplyStatusManagedResource.
func (StatusApplyStatusManagedResource) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.StatusApplyStatusManagedResource"
}

// +k8s:openapi-gen=true
type StatusApplyStatus struct {
	Status StatusApplyStatusStatus `json:"status"`
	// details may contain specific information (such as error message(s)) on the reason for the status
	Details *string `json:"details,omitempty"`
	// managedResources contains a list of managed resources (such as roles)
	ManagedResources []StatusApplyStatusManagedResource `json:"managedResources,omitempty"`
}

// NewStatusApplyStatus creates a new StatusApplyStatus object.
func NewStatusApplyStatus() *StatusApplyStatus {
	return &StatusApplyStatus{}
}

// OpenAPIModelName returns the OpenAPI model name for StatusApplyStatus.
func (StatusApplyStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.StatusApplyStatus"
}

// +k8s:openapi-gen=true
type StatusOperatorState struct {
	// lastEvaluation is the ResourceVersion last evaluated
	LastEvaluation string `json:"lastEvaluation"`
	// state describes the state of the lastEvaluation.
	// It is limited to three possible states for machine evaluation.
	State StatusOperatorStateState `json:"state"`
	// descriptiveState is an optional more descriptive state field which has no requirements on format
	DescriptiveState *string `json:"descriptiveState,omitempty"`
	// details contains any extra information that is operator-specific
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewStatusOperatorState creates a new StatusOperatorState object.
func NewStatusOperatorState() *StatusOperatorState {
	return &StatusOperatorState{}
}

// OpenAPIModelName returns the OpenAPI model name for StatusOperatorState.
func (StatusOperatorState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.StatusOperatorState"
}

// +k8s:openapi-gen=true
type Status struct {
	// ObservedGeneration is the last generation which has been applied by the controller.
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`
	// operatorStates is a map of operator ID to operator state evaluations.
	// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
	OperatorStates map[string]StatusOperatorState `json:"operatorStates,omitempty"`
	// Resources contains the status of each resource type created or updated in the API server
	// as a result of the AppManifest.
	Resources map[string]StatusApplyStatus `json:"resources"`
	// additionalFields is reserved for future use
	AdditionalFields map[string]interface{} `json:"additionalFields,omitempty"`
}

// NewStatus creates a new Status object.
func NewStatus() *Status {
	return &Status{
		Resources: map[string]StatusApplyStatus{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for Status.
func (Status) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.Status"
}

// +k8s:openapi-gen=true
type StatusApplyStatusStatus string

const (
	StatusApplyStatusStatusSuccess StatusApplyStatusStatus = "success"
	StatusApplyStatusStatusFailure StatusApplyStatusStatus = "failure"
)

// OpenAPIModelName returns the OpenAPI model name for StatusApplyStatusStatus.
func (StatusApplyStatusStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.StatusApplyStatusStatus"
}

// +k8s:openapi-gen=true
type StatusOperatorStateState string

const (
	StatusOperatorStateStateSuccess    StatusOperatorStateState = "success"
	StatusOperatorStateStateInProgress StatusOperatorStateState = "in_progress"
	StatusOperatorStateStateFailed     StatusOperatorStateState = "failed"
)

// OpenAPIModelName returns the OpenAPI model name for StatusOperatorStateState.
func (StatusOperatorStateState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.StatusOperatorStateState"
}
