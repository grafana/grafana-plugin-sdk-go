package resourceclient

import (
	"context"
	"errors"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
)

// ErrMissingResourceVersion is returned by UpdateObject when the updated object has no ResourceVersion.
var ErrMissingResourceVersion = errors.New("object is missing a ResourceVersion")

// UpdateObject ensures an object is updated by calling Get on the provided client to get the current state of the object,
// then runs updateFunc on it to update it, and finally calls UpdateInto with the updated object and provided config,
// using the ResourceVersion of the updated object. If the update fails due to a 409/Conflict, it will retry the whole process up to two times.
func UpdateObject[T runtime.Object](ctx context.Context, client resource.Client, identifier resource.Identifier, updateFunc func(obj T, isRetry bool) (T, error), opts resource.UpdateOptions) (T, error) {
	var empty T
	if client == nil {
		return empty, errors.New("client must not be nil")
	}
	if updateFunc == nil {
		return empty, errors.New("updateFunc must not be nil")
	}
	get := func() (T, error) {
		rawObj, err := client.Get(ctx, identifier)
		if err != nil {
			return empty, err
		}
		obj, ok := rawObj.(T)
		if !ok {
			return empty, errors.New("unable to cast object into provided type")
		}
		return obj, nil
	}
	obj, err := get()
	if err != nil {
		return empty, err
	}

	doUpdate := func(obj T, isRetry bool) (T, error) {
		obj, err = updateFunc(obj, isRetry)
		if err != nil {
			return empty, err
		}
		m, accErr := meta.Accessor(obj)
		if accErr != nil {
			return empty, accErr
		}
		if m.GetResourceVersion() == "" {
			return empty, ErrMissingResourceVersion
		}
		err = client.UpdateInto(ctx, identifier, obj, resource.UpdateOptions{
			ResourceVersion: m.GetResourceVersion(),
			Subresource:     opts.Subresource,
			DryRun:          opts.DryRun,
		}, obj)
		return obj, err
	}
	obj, err = doUpdate(obj, false)
	retries := 0
	for err != nil && apierrors.IsConflict(err) && retries < 2 {
		retries++
		// Decode each revision into a fresh object. Reusing obj would preserve
		// fields omitted by the server, including concurrent deletions.
		obj, err = get()
		if err != nil {
			return empty, err
		}
		obj, err = doUpdate(obj, true)
	}
	if err != nil {
		return empty, err
	}
	return obj, nil
}
