package data

import (
	"github.com/grafana/grafana-plugin-sdk-go/v4/data/internal/fieldvalues"
)

func init() { //nolint:gochecknoinits // gives data/arrow the field slices without exporting the vector types
	fieldvalues.Slice = func(field any) any { return field.(*Field).vector.slice() }
}
