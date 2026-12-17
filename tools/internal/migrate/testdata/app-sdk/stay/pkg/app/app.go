// Package app is an app that runs its own operator.
package app

import (
	"example.com/sharedlib"
	"example.com/stay/pkg/apis"
	"github.com/grafana/grafana-app-sdk/operator"
	"k8s.io/client-go/kubernetes"
)

// New returns the app's operator.
func New(_ *kubernetes.Clientset) *operator.Operator {
	_ = sharedlib.Name(&apis.Widget{})
	return operator.New()
}
