package operator

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/cache"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func TestPagedIdentityListerPreservesCreationTimestampThroughPeriodicDelivery(t *testing.T) {
	created := metav1.NewTime(time.Now().Add(-time.Minute).Truncate(time.Second))
	list := &corev1.PodList{
		ListMeta: metav1.ListMeta{ResourceVersion: "100"},
		Items: []corev1.Pod{{ObjectMeta: metav1.ObjectMeta{
			Name: "recent", Namespace: "default", ResourceVersion: "98", CreationTimestamp: created,
		}, Spec: corev1.PodSpec{NodeName: "node-1"}}},
	}
	kind := resource.Kind{Schema: resource.NewSimpleSchema("", "v1", resource.NewWrappedObject(&corev1.Pod{}),
		&resource.UntypedList{}, resource.WithKind("Pod"), resource.WithPlural("pods"))}
	read := func(context.Context, metav1.ListOptions) (runtime.Object, error) { return list, nil }

	lister, err := NewPagedIdentityLister(kind, read, 0)
	require.NoError(t, err)
	informer, err := NewIdentityPeriodicInformer(kind, lister, PeriodicInformerOptions{})
	require.NoError(t, err)
	var pods []*corev1.Pod
	_, err = NewDeltaSource(informer).AddEventHandler(cache.ResourceEventHandlerFuncs{AddFunc: func(obj any) {
		pod, ok := obj.(*corev1.Pod)
		require.True(t, ok)
		pods = append(pods, pod)
	}})
	require.NoError(t, err)
	require.NoError(t, informer.sweep(t.Context()))
	require.Len(t, pods, 1)
	require.Equal(t, created, pods[0].CreationTimestamp)
	require.Equal(t, "recent", pods[0].Name)
	require.Equal(t, "default", pods[0].Namespace)
	require.Equal(t, "98", pods[0].ResourceVersion)
	require.Empty(t, pods[0].Spec.NodeName)
}
