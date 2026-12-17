package resource

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
)

type TestCatalog struct {
	A string `json:"a"`
	B int    `json:"b"`
}

func TestTypedObject_MarshalJSONTo_Subresources(t *testing.T) {
	o := &TypedObject[any, TestCatalog]{
		Subresources: TestCatalog{A: "foo", B: 2},
	}
	var b []byte
	var err error
	assert.NotPanics(t, func() { b, err = json.Marshal(o) })
	assert.NoError(t, err)
	assert.JSONEq(t, `{"kind":"","apiVersion":"","metadata":{},"spec":null,"a":"foo","b":2}`, string(b))
}
