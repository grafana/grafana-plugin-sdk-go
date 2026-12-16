// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha2

// +k8s:openapi-gen=true
type AppManifeststatusApplyStatusManagedResource struct {
	Kind       string `json:"kind"`
	ApiVersion string `json:"apiVersion"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
}

// NewAppManifeststatusApplyStatusManagedResource creates a new AppManifeststatusApplyStatusManagedResource object.
func NewAppManifeststatusApplyStatusManagedResource() *AppManifeststatusApplyStatusManagedResource {
	return &AppManifeststatusApplyStatusManagedResource{}
}

// OpenAPIModelName returns the OpenAPI model name for AppManifeststatusApplyStatusManagedResource.
func (AppManifeststatusApplyStatusManagedResource) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.appmanifest.v1alpha2.AppManifeststatusApplyStatusManagedResource"
}

// +k8s:openapi-gen=true
type AppManifeststatusApplyStatus struct {
	Status AppManifestStatusApplyStatusStatus `json:"status"`
	// details may contain specific information (such as error message(s)) on the reason for the status
	Details *string `json:"details,omitempty"`
	// managedResources contains a list of managed resources (such as roles)
	ManagedResources []AppManifeststatusApplyStatusManagedResource `json:"managedResources,omitempty"`
}

// NewAppManifeststatusApplyStatus creates a new AppManifeststatusApplyStatus object.
func NewAppManifeststatusApplyStatus() *AppManifeststatusApplyStatus {
	return &AppManifeststatusApplyStatus{}
}

// OpenAPIModelName returns the OpenAPI model name for AppManifeststatusApplyStatus.
func (AppManifeststatusApplyStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.appmanifest.v1alpha2.AppManifeststatusApplyStatus"
}

// +k8s:openapi-gen=true
type AppManifeststatusOperatorState struct {
	// lastEvaluation is the ResourceVersion last evaluated
	LastEvaluation string `json:"lastEvaluation"`
	// state describes the state of the lastEvaluation.
	// It is limited to three possible states for machine evaluation.
	State AppManifestStatusOperatorStateState `json:"state"`
	// descriptiveState is an optional more descriptive state field which has no requirements on format
	DescriptiveState *string `json:"descriptiveState,omitempty"`
	// details contains any extra information that is operator-specific
	Details map[string]interface{} `json:"details,omitempty"`
}

// NewAppManifeststatusOperatorState creates a new AppManifeststatusOperatorState object.
func NewAppManifeststatusOperatorState() *AppManifeststatusOperatorState {
	return &AppManifeststatusOperatorState{}
}

// OpenAPIModelName returns the OpenAPI model name for AppManifeststatusOperatorState.
func (AppManifeststatusOperatorState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.appmanifest.v1alpha2.AppManifeststatusOperatorState"
}

// +k8s:openapi-gen=true
type AppManifestStatus struct {
	// ObservedGeneration is the last generation which has been applied by the controller.
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`
	// operatorStates is a map of operator ID to operator state evaluations.
	// Any operator which consumes this kind SHOULD add its state evaluation information to this field.
	OperatorStates map[string]AppManifeststatusOperatorState `json:"operatorStates,omitempty"`
	// Resources contains the status of each resource type created or updated in the API server
	// as a result of the AppManifest.
	Resources map[string]AppManifeststatusApplyStatus `json:"resources"`
	// additionalFields is reserved for future use
	AdditionalFields map[string]interface{} `json:"additionalFields,omitempty"`
}

// NewAppManifestStatus creates a new AppManifestStatus object.
func NewAppManifestStatus() *AppManifestStatus {
	return &AppManifestStatus{
		Resources: map[string]AppManifeststatusApplyStatus{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for AppManifestStatus.
func (AppManifestStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.appmanifest.v1alpha2.AppManifestStatus"
}

// +k8s:openapi-gen=true
type AppManifestStatusApplyStatusStatus string

const (
	AppManifestStatusApplyStatusStatusSuccess AppManifestStatusApplyStatusStatus = "success"
	AppManifestStatusApplyStatusStatusFailure AppManifestStatusApplyStatusStatus = "failure"
)

// OpenAPIModelName returns the OpenAPI model name for AppManifestStatusApplyStatusStatus.
func (AppManifestStatusApplyStatusStatus) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.appmanifest.v1alpha2.AppManifestStatusApplyStatusStatus"
}

// +k8s:openapi-gen=true
type AppManifestStatusOperatorStateState string

const (
	AppManifestStatusOperatorStateStateSuccess    AppManifestStatusOperatorStateState = "success"
	AppManifestStatusOperatorStateStateInProgress AppManifestStatusOperatorStateState = "in_progress"
	AppManifestStatusOperatorStateStateFailed     AppManifestStatusOperatorStateState = "failed"
)

// OpenAPIModelName returns the OpenAPI model name for AppManifestStatusOperatorStateState.
func (AppManifestStatusOperatorStateState) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.appmanifest.v1alpha2.AppManifestStatusOperatorStateState"
}
