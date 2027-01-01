package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/gotypes/testdata/fields/shared"
)

type Note struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Data   shared.Payload `json:"spec"`
	Status metav1.Status  `json:"status,omitempty"`
}
