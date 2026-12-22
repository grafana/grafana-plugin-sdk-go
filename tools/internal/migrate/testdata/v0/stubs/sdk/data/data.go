// Package data is a stub of plugin SDK v0's data package.
package data

// Field is a column.
type Field struct{ Name string }

// Labels are a field's labels.
type Labels map[string]string

// NewField returns a field.
func NewField(name string, labels Labels, values interface{}) *Field { return &Field{Name: name} }

// Frame is a table.
type Frame struct {
	Name   string
	Fields []*Field
}

// Frames are frames.
type Frames []*Frame

// NewFrame returns a frame.
func NewFrame(name string, fields ...*Field) *Frame { return &Frame{Name: name, Fields: fields} }
