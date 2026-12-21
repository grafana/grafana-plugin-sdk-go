package routes

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

func TestDecodeQuery(t *testing.T) {
	type label string
	type params struct {
		Name    *label    `json:"file-name,omitempty"`
		Count   int8      `json:"count"`
		Active  *bool     `json:"active"`
		Ratios  []float64 `json:"ratios"`
		Tags    *[]string `json:"tags"`
		Default string
	}
	p := params{Default: "keep"}
	require.NoError(t, DecodeQuery("file-name=hello+world&count=-1&active=false&ratios=1e2&ratios=0.1&tags=&tags=two&unused=x", &p, "count"))
	require.Equal(t, params{Name: new(label("hello world")), Count: -1, Active: new(false), Ratios: []float64{100, 0.1}, Tags: &[]string{"", "two"}, Default: "keep"}, p)
	for _, raw := range []string{"file-name=a&file-name=b", "file-name=%ff", "count=128", "count=01", "count=null", "ratios=1&ratios=x", "active=1", "bad=%ZZ"} {
		require.Error(t, DecodeQuery(raw, &params{}), raw)
	}
	require.ErrorContains(t, DecodeQuery("", &p, "missing"), "missing query parameter missing")
	require.Error(t, DecodeQuery("", (*params)(nil)))
}

func TestWriteJSON(t *testing.T) {
	for _, tc := range []struct {
		result any
		err    error
		code   int
	}{
		{true, nil, 200},
		{nil, apierrors.NewBadRequest("invalid input"), 400},
		{nil, errors.New("private"), 500},
		{make(chan int), nil, 500},
	} {
		w := httptest.NewRecorder()
		WriteJSON(w, tc.result, tc.err)
		require.Equal(t, tc.code, w.Code)
		require.NotContains(t, w.Body.String(), "private")
		if w.Code != http.StatusInternalServerError {
			require.Equal(t, "application/json", w.Header().Get("Content-Type"))
		}
		if w.Code == http.StatusBadRequest {
			require.Contains(t, w.Body.String(), "invalid input")
		}
	}
}
