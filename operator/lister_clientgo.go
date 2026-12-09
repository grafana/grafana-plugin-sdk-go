package operator

import (
	"context"
	"errors"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// PageFunc reads one client-go LIST page. The caller binds the kind, namespace
// and selectors. The lister supplies the limit and continuation token.
type PageFunc func(context.Context, metav1.ListOptions) (runtime.Object, error)

// NewPagedIdentityLister reads all pages of a client-go LIST and projects each
// item to its namespace, name, resource version, and creation time using the
// kind's object type. A nonpositive page size uses DefaultListerPageSize.
func NewPagedIdentityLister(kind resource.Kind, read PageFunc, pageSize int64) (ResourceLister, error) {
	if kind.Schema == nil || read == nil {
		return nil, errors.New("paged lister requires a kind and page function")
	}
	if pageSize <= 0 {
		pageSize = DefaultListerPageSize
	}
	return pagedIdentityLister{kind: kind, read: read, pageSize: pageSize}, nil
}

type pagedIdentityLister struct {
	kind     resource.Kind
	read     PageFunc
	pageSize int64
}

func (l pagedIdentityLister) List(ctx context.Context) ([]resource.Object, string, error) {
	return collectListPages(ctx, func(ctx context.Context, token string) (listPage, error) {
		page, err := l.read(ctx, metav1.ListOptions{Limit: l.pageSize, Continue: token})
		if err != nil {
			return listPage{}, err
		}
		accessor, err := meta.ListAccessor(page)
		if err != nil {
			return listPage{}, err
		}
		items, err := meta.ExtractList(page)
		if err != nil {
			return listPage{}, err
		}
		objects := make([]resource.Object, 0, len(items))
		for _, obj := range items {
			item, err := meta.Accessor(obj)
			if err != nil {
				return listPage{}, err
			}
			id := resource.Identifier{Namespace: item.GetNamespace(), Name: item.GetName()}
			projected := l.kind.NewIdentityObject(id, item.GetResourceVersion())
			projected.SetCreationTimestamp(item.GetCreationTimestamp())
			objects = append(objects, projected)
		}
		return listPage{objects: objects, version: accessor.GetResourceVersion(), next: accessor.GetContinue()}, nil
	})
}
