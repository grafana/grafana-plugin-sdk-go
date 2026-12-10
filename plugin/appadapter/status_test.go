package appadapter

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

type testAdmissionError struct{}

func (testAdmissionError) Error() string   { return "title is required" }
func (testAdmissionError) StatusCode() int { return 422 }
func (testAdmissionError) Reason() string  { return "Invalid" }

func TestToStatusResult(t *testing.T) {
	t.Run("plain error", func(t *testing.T) {
		r := toStatusResult(errors.New("boom"))
		require.Equal(t, "Failure", r.GetStatus())
		require.Equal(t, "boom", r.GetMessage())
		require.Zero(t, r.GetCode())
		require.Empty(t, r.GetReason())
	})

	t.Run("admission error, wrapped", func(t *testing.T) {
		r := toStatusResult(fmt.Errorf("validate: %w", testAdmissionError{}))
		require.Equal(t, "Failure", r.GetStatus())
		require.Equal(t, "validate: title is required", r.GetMessage())
		require.EqualValues(t, 422, r.GetCode())
		require.Equal(t, "Invalid", r.GetReason())
	})

	t.Run("API status", func(t *testing.T) {
		r := toStatusResult(apierrors.NewNotFound(schema.GroupResource{Group: "g", Resource: "widgets"}, "w1"))
		require.EqualValues(t, 404, r.GetCode())
		require.Equal(t, "NotFound", r.GetReason())
		require.Equal(t, "w1", r.GetDetails().GetName())
	})
}
