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

// UpdateObject reads the current object, applies updateFunc and returns the server response.
// On conflict it retries up to twice, reading a fresh object before each retry.
func UpdateObject[T runtime.Object](ctx context.Context, client resource.Client, identifier resource.Identifier, updateFunc func(obj T, isRetry bool) (T, error), opts resource.UpdateOptions) (T, error) {
	var empty T
	if client == nil {
		return empty, errors.New("client must not be nil")
	}
	if updateFunc == nil {
		return empty, errors.New("updateFunc must not be nil")
	}
	for attempt := 0; ; attempt++ {
		obj, err := typedResult[T](client.Get(ctx, identifier))
		if err != nil {
			return empty, err
		}
		obj, err = updateFunc(obj, attempt > 0)
		if err == nil {
			m, accessErr := meta.Accessor(obj)
			if accessErr != nil {
				return empty, accessErr
			}
			opts.ResourceVersion = m.GetResourceVersion()
			if opts.ResourceVersion == "" {
				return empty, ErrMissingResourceVersion
			}
			obj, err = typedResult[T](client.Update(ctx, identifier, obj, opts))
		}
		if err == nil {
			return obj, nil
		}
		if attempt >= 2 || !apierrors.IsConflict(err) {
			return empty, err
		}
	}
}
