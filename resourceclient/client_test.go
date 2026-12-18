package resourceclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var (
	testSchema = resource.NewSimpleSchema("group", "version", &resource.TypedSpecObject[testSpec]{}, &resource.TypedList[*resource.TypedSpecObject[testSpec]]{}, resource.WithKind("test"))
	testKind   = resource.Kind{
		Schema: testSchema,
	}
	responseObj       = getTestObject()
	k8sResponseObject = struct {
		metav1.TypeMeta   `json:",inline"`
		metav1.ObjectMeta `json:"metadata"`
		Spec              testSpec `json:"spec"`
	}{
		Kind: responseObj.GroupVersionKind().Kind,
		APIVersion: schema.GroupVersion{
			Group:   responseObj.GroupVersionKind().Group,
			Version: responseObj.GroupVersionKind().Version,
		}.Identifier(),
		Name:            responseObj.GetName(),
		Namespace:       responseObj.GetNamespace(),
		ResourceVersion: responseObj.GetResourceVersion(),
		Labels:          responseObj.GetLabels(),
		Spec:            responseObj.Spec,
	}
	responseBytes, _ = json.Marshal(k8sResponseObject)
)

func TestClient_Get(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	id := resource.Identifier{
		Namespace: "ns",
		Name:      "testo",
	}
	ctx := context.TODO()

	t.Run("http error", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.WriteHeader(http.StatusBadRequest)
		}

		resp, err := client.Get(ctx, id)
		assert.Nil(t, resp)
		require.NotNil(t, err)
		cast, ok := err.(apierrors.APIStatus)
		require.True(t, ok)
		assert.Equal(t, http.StatusBadRequest, int(cast.Status().Code))
	})

	t.Run("success", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		resp, err := client.Get(ctx, id)
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(resp))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(resp))
		assert.Equal(t, responseObj.GetSpec(), specOf(resp))
	})
}

func TestClient_GetInto(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	id := resource.Identifier{
		Namespace: "ns",
		Name:      "testo",
	}
	ctx := context.TODO()

	t.Run("nil into", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Fail(t, "HTTP request should not be made for nil into")
		}

		err := client.GetInto(ctx, id, nil)
		assert.Equal(t, fmt.Errorf("into cannot be nil"), err)
	})

	t.Run("http error", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.WriteHeader(http.StatusBadRequest)
		}

		into := resource.TypedSpecObject[any]{}
		err := client.GetInto(ctx, id, &into)
		assert.Equal(t, resource.TypedSpecObject[any]{}, into)
		require.NotNil(t, err)
		cast, ok := err.(apierrors.APIStatus)
		require.True(t, ok)
		assert.Equal(t, http.StatusBadRequest, int(cast.Status().Code))
	})

	t.Run("success", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		into := resource.TypedSpecObject[testSpec]{}
		err := client.GetInto(ctx, id, &into)
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(&into))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(&into))
		assert.Equal(t, responseObj.Spec, into.Spec)
	})
}

func TestClient_Create(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	id := resource.Identifier{
		Namespace: "ns",
		Name:      "testo",
	}
	ctx := context.TODO()

	t.Run("nil obj", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Fail(t, "HTTP request should not be made for nil obj")
		}

		resp, err := client.Create(ctx, id, nil, resource.CreateOptions{})
		assert.Nil(t, resp)
		assert.Equal(t, fmt.Errorf("obj cannot be nil"), err)
	})

	t.Run("http error", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.WriteHeader(http.StatusBadRequest)
		}

		resp, err := client.Create(ctx, id, getTestObject(), resource.CreateOptions{})
		assert.Nil(t, resp)
		require.NotNil(t, err)
		cast, ok := err.(apierrors.APIStatus)
		require.True(t, ok)
		assert.Equal(t, http.StatusBadRequest, int(cast.Status().Code))
	})

	t.Run("success", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			require.Nil(t, json.Unmarshal(body, &posted))
			// id info should have overwritten StaticMeta in object:
			assert.Equal(t, id.Namespace, posted.ObjectMetadata.Namespace)
			assert.Equal(t, id.Name, posted.ObjectMetadata.Name)
			assert.Equal(t, responseObj.Spec, posted.Spec)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s", id.Namespace, testSchema.Resource()), r.URL.Path)
		}

		resp, err := client.Create(ctx, id, getTestObject(), resource.CreateOptions{})
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(resp))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(resp))
		assert.Equal(t, responseObj.GetSpec(), specOf(resp))
	})
}

func TestClient_CreateInto(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	id := resource.Identifier{
		Namespace: "ns",
		Name:      "testo",
	}
	ctx := context.TODO()

	t.Run("nil obj", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Fail(t, "HTTP request should not be made for nil obj")
		}

		err := client.CreateInto(ctx, id, nil, resource.CreateOptions{}, nil)
		assert.Equal(t, fmt.Errorf("obj cannot be nil"), err)
	})

	t.Run("nil into", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Fail(t, "HTTP request should not be made for nil into")
		}

		err := client.CreateInto(ctx, id, getTestObject(), resource.CreateOptions{}, nil)
		assert.Equal(t, fmt.Errorf("into cannot be nil"), err)
	})

	t.Run("http error", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.WriteHeader(http.StatusBadRequest)
		}

		err := client.CreateInto(ctx, id, getTestObject(), resource.CreateOptions{}, &resource.TypedSpecObject[any]{})
		require.NotNil(t, err)
		cast, ok := err.(apierrors.APIStatus)
		require.True(t, ok)
		assert.Equal(t, http.StatusBadRequest, int(cast.Status().Code))
	})

	t.Run("success", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			require.Nil(t, json.Unmarshal(body, &posted))
			// id info should have overwritten StaticMeta in object:
			assert.Equal(t, id.Namespace, posted.ObjectMetadata.Namespace)
			assert.Equal(t, id.Name, posted.ObjectMetadata.Name)
			assert.Equal(t, responseObj.Spec, posted.Spec)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s", id.Namespace, testSchema.Resource()), r.URL.Path)
		}

		into := resource.TypedSpecObject[testSpec]{}
		err := client.CreateInto(ctx, id, getTestObject(), resource.CreateOptions{}, &into)
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(&into))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(&into))
		assert.Equal(t, responseObj.GetSpec(), into.GetSpec())
	})
}

func TestClient_Update(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	id := resource.Identifier{
		Namespace: "ns",
		Name:      "testo",
	}
	ctx := context.TODO()

	t.Run("nil obj", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Fail(t, "HTTP request should not be made for nil obj")
		}

		resp, err := client.Update(ctx, id, nil, resource.UpdateOptions{})
		assert.Nil(t, resp)
		assert.Equal(t, fmt.Errorf("obj cannot be nil"), err)
	})

	t.Run("http error", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.WriteHeader(http.StatusBadRequest)
		}

		resp, err := client.Update(ctx, id, getTestObject(), resource.UpdateOptions{})
		assert.Nil(t, resp)
		require.NotNil(t, err)
		cast, ok := err.(apierrors.APIStatus)
		require.True(t, ok)
		assert.Equal(t, http.StatusBadRequest, int(cast.Status().Code))
	})

	t.Run("success, explicit RV", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			assert.Nil(t, json.Unmarshal(body, &posted))
			// id info should have overwritten StaticMeta in object:
			assert.Equal(t, id.Namespace, posted.ObjectMetadata.Namespace)
			assert.Equal(t, id.Name, posted.ObjectMetadata.Name)
			assert.Equal(t, responseObj.Spec, posted.Spec)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		resp, err := client.Update(ctx, id, getTestObject(), resource.UpdateOptions{
			ResourceVersion: responseObj.GetResourceVersion(),
		})
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(resp))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(resp))
		assert.Equal(t, responseObj.GetSpec(), specOf(resp))
	})

	t.Run("object RV", func(t *testing.T) {
		var methods []string
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			methods = append(methods, r.Method)
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			assert.Nil(t, json.Unmarshal(body, &posted))
			// The object's own version is the precondition, not the stored one.
			assert.Equal(t, "rev1", posted.ObjectMetadata.ResourceVersion)
			writer.WriteHeader(http.StatusConflict)
		}

		_, err := client.Update(ctx, id, getTestObject(), resource.UpdateOptions{})
		assert.True(t, apierrors.IsConflict(err), "got %v", err)
		assert.Equal(t, []string{http.MethodPut}, methods)
	})

	t.Run("option RV overrides object RV", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPut, r.Method)
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			assert.Nil(t, json.Unmarshal(body, &posted))
			assert.Equal(t, "rev2", posted.ObjectMetadata.ResourceVersion)
			writer.Write(responseBytes)
		}

		_, err := client.Update(ctx, id, getTestObject(), resource.UpdateOptions{ResourceVersion: "rev2"})
		assert.Nil(t, err)
	})

	t.Run("success, no RV", func(t *testing.T) {
		gets := 0
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				// Get to get RV
				gets++
				writer.Write(responseBytes)
				return
			}
			assert.Equal(t, http.MethodPut, r.Method)
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			assert.Nil(t, json.Unmarshal(body, &posted))
			// With no version anywhere, the stored object's version is sent.
			assert.Equal(t, responseObj.GetResourceVersion(), posted.ObjectMetadata.ResourceVersion)
			// id info should have overwritten StaticMeta in object:
			assert.Equal(t, id.Namespace, posted.ObjectMetadata.Namespace)
			assert.Equal(t, id.Name, posted.ObjectMetadata.Name)
			assert.Equal(t, responseObj.Spec, posted.Spec)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		obj := getTestObject()
		obj.SetResourceVersion("")
		resp, err := client.Update(ctx, id, obj, resource.UpdateOptions{})
		assert.Nil(t, err)
		assert.Equal(t, 1, gets)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(resp))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(resp))
		assert.Equal(t, responseObj.GetSpec(), specOf(resp))
	})

	t.Run("success, subresource", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPut, r.Method)
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			assert.Nil(t, json.Unmarshal(body, &posted))
			// id info should have overwritten StaticMeta in object:
			assert.Equal(t, id.Namespace, posted.ObjectMetadata.Namespace)
			assert.Equal(t, id.Name, posted.ObjectMetadata.Name)
			assert.Equal(t, responseObj.Spec, posted.Spec)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s/status", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		resp, err := client.Update(ctx, id, getTestObject(), resource.UpdateOptions{
			ResourceVersion: responseObj.GetResourceVersion(),
			Subresource:     "status",
		})
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(resp))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(resp))
		assert.Equal(t, responseObj.GetSpec(), specOf(resp))
	})
}

func TestClient_UpdateInto(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	id := resource.Identifier{
		Namespace: "ns",
		Name:      "testo",
	}
	ctx := context.TODO()

	t.Run("nil obj", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Fail(t, "HTTP request should not be made for nil obj")
		}

		err := client.UpdateInto(ctx, id, nil, resource.UpdateOptions{}, nil)
		assert.Equal(t, fmt.Errorf("obj cannot be nil"), err)
	})

	t.Run("nil into", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Fail(t, "HTTP request should not be made for nil into")
		}

		err := client.UpdateInto(ctx, id, getTestObject(), resource.UpdateOptions{}, nil)
		assert.Equal(t, fmt.Errorf("into cannot be nil"), err)
	})

	t.Run("http error", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.WriteHeader(http.StatusBadRequest)
		}

		err := client.UpdateInto(ctx, id, getTestObject(), resource.UpdateOptions{}, getTestObject())
		require.NotNil(t, err)
		cast, ok := err.(apierrors.APIStatus)
		require.True(t, ok)
		assert.Equal(t, http.StatusBadRequest, int(cast.Status().Code))
	})

	t.Run("success, explicit RV", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			assert.Nil(t, json.Unmarshal(body, &posted))
			// id info should have overwritten StaticMeta in object:
			assert.Equal(t, id.Namespace, posted.ObjectMetadata.Namespace)
			assert.Equal(t, id.Name, posted.ObjectMetadata.Name)
			assert.Equal(t, responseObj.Spec, posted.Spec)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		into := resource.TypedSpecObject[testSpec]{}
		err := client.UpdateInto(ctx, id, getTestObject(), resource.UpdateOptions{
			ResourceVersion: responseObj.GetResourceVersion(),
		}, &into)
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(&into))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(&into))
		assert.Equal(t, responseObj.GetSpec(), into.GetSpec())
	})

	t.Run("success, no RV", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				// Get to get RV
				writer.Write(responseBytes)
				return
			}
			assert.Equal(t, http.MethodPut, r.Method)
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			assert.Nil(t, json.Unmarshal(body, &posted))
			// id info should have overwritten StaticMeta in object:
			assert.Equal(t, id.Namespace, posted.ObjectMetadata.Namespace)
			assert.Equal(t, id.Name, posted.ObjectMetadata.Name)
			assert.Equal(t, responseObj.Spec, posted.Spec)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		into := resource.TypedSpecObject[testSpec]{}
		err := client.UpdateInto(ctx, id, getTestObject(), resource.UpdateOptions{}, &into)
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(&into))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(&into))
		assert.Equal(t, responseObj.GetSpec(), into.GetSpec())
	})

	t.Run("success, subresource", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPut, r.Method)
			body, err := io.ReadAll(r.Body)
			require.Nil(t, err)
			posted := submittedObj{}
			assert.Nil(t, json.Unmarshal(body, &posted))
			// id info should have overwritten StaticMeta in object:
			assert.Equal(t, id.Namespace, posted.ObjectMetadata.Namespace)
			assert.Equal(t, id.Name, posted.ObjectMetadata.Name)
			assert.Equal(t, responseObj.Spec, posted.Spec)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s/status", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		into := resource.TypedSpecObject[testSpec]{}
		err := client.UpdateInto(ctx, id, getTestObject(), resource.UpdateOptions{
			ResourceVersion: responseObj.GetResourceVersion(),
			Subresource:     "status",
		}, &into)
		assert.Nil(t, err)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(&into))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(&into))
		assert.Equal(t, responseObj.GetSpec(), into.GetSpec())
	})
}

func TestClient_Delete(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	id := resource.Identifier{
		Namespace: "ns",
		Name:      "testo",
	}
	ctx := context.TODO()

	t.Run("http error", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.WriteHeader(http.StatusBadRequest)
		}

		err := client.Delete(ctx, id, resource.DeleteOptions{})
		require.NotNil(t, err)
		cast, ok := err.(apierrors.APIStatus)
		require.True(t, ok)
		assert.Equal(t, http.StatusBadRequest, int(cast.Status().Code))
	})

	t.Run("success", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodDelete, r.Method)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
		}

		err := client.Delete(ctx, id, resource.DeleteOptions{})
		assert.Nil(t, err)
	})

	t.Run("propagationPolicy", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodDelete, r.Method)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			opts := metav1.DeleteOptions{}
			require.NoError(t, json.Unmarshal(body, &opts))
			assert.Equal(t, "DeleteOptions", opts.Kind)
			assert.Equal(t, "meta.k8s.io/v1", opts.APIVersion)
			assert.Equal(t, metav1.DeletePropagationForeground, *opts.PropagationPolicy)
		}

		err := client.Delete(ctx, id, resource.DeleteOptions{
			PropagationPolicy: resource.DeleteOptionsPropagationPolicyForeground,
		})
		assert.Nil(t, err)
	})

	t.Run("preconditions", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodDelete, r.Method)
			writer.Write(responseBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s/%s", id.Namespace, testSchema.Resource(), id.Name), r.URL.Path)
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			opts := metav1.DeleteOptions{}
			require.NoError(t, json.Unmarshal(body, &opts))
			assert.Equal(t, "DeleteOptions", opts.Kind)
			assert.Equal(t, "meta.k8s.io/v1", opts.APIVersion)
			assert.NotNil(t, opts.Preconditions)
			assert.Equal(t, "123", *opts.Preconditions.ResourceVersion)
			assert.Equal(t, types.UID("abc"), *opts.Preconditions.UID)
		}

		err := client.Delete(ctx, id, resource.DeleteOptions{
			Preconditions: resource.DeleteOptionsPreconditions{
				ResourceVersion: "123",
				UID:             "abc",
			},
		})
		assert.Nil(t, err)
	})
}

func TestClient_List(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	ctx := context.TODO()
	ns := "ns"
	listResp := testList{
		Kind:     responseObj.GroupVersionKind().Kind,
		Metadata: metav1.ListMeta{},
		Items: []submittedObj{{
			TypeMeta:       k8sResponseObject.TypeMeta,
			ObjectMetadata: k8sResponseObject.ObjectMeta,
			Spec:           responseObj.Spec,
		}},
	}

	t.Run("http error", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			writer.WriteHeader(http.StatusBadRequest)
		}

		list, err := client.List(ctx, ns, resource.ListOptions{})
		assert.Nil(t, list)
		require.NotNil(t, err)
		cast, ok := err.(apierrors.APIStatus)
		require.True(t, ok)
		assert.Equal(t, http.StatusBadRequest, int(cast.Status().Code))
	})

	t.Run("success, no options", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodGet, r.Method)
			listBytes, err := json.Marshal(listResp)
			assert.Nil(t, err)
			writer.Write(listBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s", ns, testSchema.Resource()), r.URL.Path)
		}

		list, err := client.List(ctx, ns, resource.ListOptions{})
		assert.Nil(t, err)
		assert.NotNil(t, list)
		assert.Len(t, list.GetItems(), 1)
		item, ok := list.GetItems()[0].(*resource.TypedSpecObject[testSpec])
		assert.True(t, ok)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(item))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(item))
		assert.Equal(t, responseObj.GetSpec(), item.GetSpec())
	})

	t.Run("success, with filters", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodGet, r.Method)
			// Check for filter params
			assert.Equal(t, "a,b", r.URL.Query().Get("labelSelector"))
			listBytes, err := json.Marshal(listResp)
			assert.Nil(t, err)
			writer.Write(listBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s", ns, testSchema.Resource()), r.URL.Path)
		}

		list, err := client.List(ctx, ns, resource.ListOptions{
			LabelFilters: []string{"a", "b"},
		})
		assert.Nil(t, err)
		assert.NotNil(t, list)
		assert.Len(t, list.GetItems(), 1)
		item, ok := list.GetItems()[0].(*resource.TypedSpecObject[testSpec])
		assert.True(t, ok)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(item))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(item))
		assert.Equal(t, responseObj.GetSpec(), item.GetSpec())
	})
	t.Run("success, with field selectors", func(t *testing.T) {
		server.responseFunc = func(writer http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodGet, r.Method)
			// Check for filter params
			assert.Equal(t, "a,b", r.URL.Query().Get("fieldSelector"))
			listBytes, err := json.Marshal(listResp)
			assert.Nil(t, err)
			writer.Write(listBytes)
			writer.WriteHeader(http.StatusOK)
			assert.Equal(t, fmt.Sprintf("/apis/group/version/namespaces/%s/%s", ns, testSchema.Resource()), r.URL.Path)
		}

		list, err := client.List(ctx, ns, resource.ListOptions{
			FieldSelectors: []string{"a", "b"},
		})
		assert.Nil(t, err)
		assert.NotNil(t, list)
		assert.Len(t, list.GetItems(), 1)
		item, ok := list.GetItems()[0].(*resource.TypedSpecObject[testSpec])
		assert.True(t, ok)
		assert.Equal(t, fullIdentifierOf(responseObj), fullIdentifierOf(item))
		assert.Equal(t, objectMetaOf(responseObj), objectMetaOf(item))
		assert.Equal(t, responseObj.GetSpec(), item.GetSpec())
	})
}

func getTestObject() *resource.TypedSpecObject[testSpec] {
	return &resource.TypedSpecObject[testSpec]{
		Kind:            testSchema.Kind(),
		APIVersion:      fmt.Sprintf("%s/%s", testSchema.Group(), testSchema.Version()),
		Namespace:       "namespace",
		Name:            "name",
		ResourceVersion: "rev1",
		Generation:      0,
		Labels: map[string]string{
			"foo":  "bar",
			"test": "value",
		},
		Spec: testSpec{
			Test1: "111",
			Test2: "test",
		},
	}
}

type testList struct {
	metav1.TypeMeta `json:",inline"`
	Metadata        metav1.ListMeta `json:"metadata"`
	Items           []submittedObj  `json:"items"`
}

type submittedObj struct {
	metav1.TypeMeta `json:",inline"`
	ObjectMetadata  metav1.ObjectMeta `json:"metadata"`
	Spec            testSpec          `json:"spec"`
}

type testSpec struct {
	Test1 string
	Test2 string
}

type testServer struct {
	*httptest.Server
	responseFunc func(http.ResponseWriter, *http.Request)
}

func getClientTestSetup(kind resource.Kind) (*Client, *testServer) {
	s := testServer{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if s.responseFunc != nil {
			s.responseFunc(writer, request)
		}
	}))
	s.Server = server
	api, _ := NewHTTPAPIClient(server.URL, server.Client())
	client, _ := NewClient(api, kind, ClientConfig{})
	return client, &s
}

// objectMetaOf returns the object metadata fields the tests compare.
func objectMetaOf(obj any) metav1.ObjectMeta {
	o, err := meta.Accessor(obj)
	if err != nil {
		panic(err)
	}
	return metav1.ObjectMeta{
		UID:               o.GetUID(),
		ResourceVersion:   o.GetResourceVersion(),
		Generation:        o.GetGeneration(),
		Labels:            o.GetLabels(),
		Annotations:       o.GetAnnotations(),
		CreationTimestamp: o.GetCreationTimestamp(),
		DeletionTimestamp: o.GetDeletionTimestamp(),
		Finalizers:        o.GetFinalizers(),
	}
}

// fullIdentifierOf returns the identifier of a typed object.
func fullIdentifierOf(obj any) resource.FullIdentifier {
	o, err := resource.Accessor(obj)
	if err != nil {
		panic(err)
	}
	return resource.FullIdentifierOf(o)
}

// specOf returns the spec of a typed object.
func specOf(obj any) any {
	o, err := resource.Accessor(obj)
	if err != nil {
		panic(err)
	}
	spec, _ := o.GetSpec()
	return spec
}

func TestListScopeValidation(t *testing.T) {
	api, err := NewHTTPAPIClient("http://example.invalid", &http.Client{Transport: noRequestTransport{t}})
	require.NoError(t, err)
	kind := testKind
	kind.Schema = resource.NewSimpleSchema("group", "version", &resource.TypedSpecObject[testSpec]{}, &resource.TypedList[*resource.TypedSpecObject[testSpec]]{}, resource.WithNamespaced(false))
	registry := NewClientRegistry(api, DefaultClientConfig())
	for _, build := range []func() (resource.Client, error){
		func() (resource.Client, error) { return NewClient(api, kind, DefaultClientConfig()) },
		func() (resource.Client, error) { return registry.ClientFor(kind) },
	} {
		client, err := build()
		require.NoError(t, err)
		_, listErr := client.List(t.Context(), "tenant", resource.ListOptions{})
		require.ErrorContains(t, listErr, "cannot list cluster-scoped")
		intoErr := client.ListInto(t.Context(), "tenant", resource.ListOptions{}, kind.ZeroListValue())
		require.EqualError(t, intoErr, listErr.Error())
	}
}

type noRequestTransport struct{ t *testing.T }

func (r noRequestTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.t.Fatal("invalid scope reached the API server")
	return nil, fmt.Errorf("unexpected request")
}

func TestUpdateObjectRetryUsesFreshServerState(t *testing.T) {
	type object = resource.TypedSpecObject[map[string]string]
	kind := resource.Kind{Schema: resource.NewSimpleSchema("group", "v1", &object{}, &resource.TypedList[*object]{}, resource.WithKind("Thing"))}
	client, server := getClientTestSetup(kind)
	defer server.Close()
	gets, puts := 0, 0
	server.responseFunc = func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			gets++
			if gets == 1 {
				_, _ = io.WriteString(w, `{"metadata":{"name":"test","namespace":"ns","resourceVersion":"1","labels":{"removed":"old"}},"spec":{"removed":"old","keep":"old"}}`)
			} else {
				_, _ = io.WriteString(w, `{"metadata":{"name":"test","namespace":"ns","resourceVersion":"2"},"spec":{"keep":"new"}}`)
			}
		case http.MethodPut:
			puts++
			var obj object
			if err := resource.ReadJSON(r.Body, &obj); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if puts == 1 {
				w.WriteHeader(http.StatusConflict)
				return
			}
			assert.Equal(t, map[string]string{"keep": "new", "mine": "edit"}, obj.Spec)
			assert.Empty(t, obj.Labels)
			assert.Equal(t, "2", obj.ResourceVersion)
			_ = resource.WriteJSON(w, &obj)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}
	updated, err := UpdateObject(t.Context(), client, resource.Identifier{Namespace: "ns", Name: "test"}, func(obj *object, retry bool) (*object, error) {
		if retry {
			require.NotContains(t, obj.Spec, "removed")
			require.Empty(t, obj.Labels)
		}
		obj.Spec["mine"] = "edit"
		return obj, nil
	}, resource.UpdateOptions{})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"keep": "new", "mine": "edit"}, updated.Spec)
	require.Equal(t, 2, gets)
	require.Equal(t, 2, puts)
}
