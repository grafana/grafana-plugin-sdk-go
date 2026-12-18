package resourceclient

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

type k8sListWithItems struct {
	metav1.TypeMeta `json:",inline"`
	Metadata        metav1.ListMeta     `json:"metadata"`
	Items           []jsonv1.RawMessage `json:"items"`
}

//nolint:staticcheck
func rawToListWithParser(raw []byte, into resource.ListObject, itemParser func([]byte) (runtime.Object, error)) error {
	um := k8sListWithItems{}
	err := json.Unmarshal(raw, &um, jsonv1.DefaultOptionsV1())
	if err != nil {
		return err
	}
	// Attempt to parse all items in the list before setting the parsed metadata,
	// as the parser could return an error, and we don't want to _partially_ unmarshal the list (just metadata) into `into`
	items := make([]runtime.Object, 0)
	for _, item := range um.Items {
		parsed, err := itemParser(item)
		if err != nil {
			return err
		}
		items = append(items, parsed)
	}
	into.SetResourceVersion(um.Metadata.ResourceVersion)
	into.SetGroupVersionKind(um.GroupVersionKind())
	into.SetSelfLink(um.Metadata.SelfLink)
	into.SetContinue(um.Metadata.Continue)
	into.SetRemainingItemCount(um.Metadata.GetRemainingItemCount())
	into.SetItems(items)
	return nil
}

var metaV1Fields = getV1ObjectMetaFields()

// grafanaMetadataAnnotations maps the metadata fields Grafana stores in its own annotations
// to their annotation keys.
var grafanaMetadataAnnotations = map[string]string{
	"createdBy":       resource.AnnoKeyCreatedBy,
	"updatedBy":       resource.AnnoKeyUpdatedBy,
	"updateTimestamp": resource.AnnoKeyUpdatedTimestamp,
}

func marshalJSONPatch(patch resource.PatchRequest) ([]byte, error) {
	// Translate annotation-backed metadata to its wire path.
	for idx, op := range patch.Operations {
		// We don't allow a patch on the metadata object as a whole
		if op.Path == "/metadata" {
			return nil, errors.New("cannot patch entire metadata object")
		}

		// We only need to (possibly) correct patch operations for the metadata
		if len(op.Path) < len("/metadata/") || op.Path[:len("/metadata/")] != "/metadata/" {
			continue
		}
		parts := strings.Split(strings.Trim(op.Path, "/"), "/")
		if len(parts) <= 1 {
			return nil, errors.New("invalid patch path")
		}
		if _, ok := metaV1Fields[parts[1]]; ok {
			// Normal kube metadata
			continue
		}
		// createdBy, updatedBy and updateTimestamp are kept in Grafana's annotations (see resource.Accessor).
		// Any other path is not part of the object's metadata.
		key, ok := grafanaMetadataAnnotations[parts[1]]
		if !ok || len(parts) > 2 {
			return nil, fmt.Errorf("cannot patch %s: not an ObjectMeta field; patch /metadata/annotations/<key> instead", op.Path)
		}
		// Replace '/' with '~1' for encoding into a patch path.
		op.Path = "/metadata/annotations/" + strings.ReplaceAll(key, "/", "~1")
		if op.Operation == resource.PatchOpReplace {
			op.Operation = resource.PatchOpAdd // We change this for safety--they behave the same within a map, but if they key is absent, replace won't work
		}
		patch.Operations[idx] = op
	}
	return json.Marshal(patch.Operations, jsonv1.DefaultOptionsV1())
}

func getV1ObjectMetaFields() map[string]struct{} {
	fields := make(map[string]struct{})
	typ := reflect.TypeFor[metav1.ObjectMeta]()
	for field := range typ.Fields() {
		jsonTag := field.Tag.Get("json")
		if len(jsonTag) == 0 || jsonTag[0] == '-' || jsonTag[0] == ',' {
			continue
		}
		if idx := strings.Index(jsonTag, ","); idx > 0 {
			jsonTag = jsonTag[:idx]
		}
		fields[jsonTag] = struct{}{}
	}
	return fields
}
