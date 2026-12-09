// Package fieldvalues gives the data/arrow package direct access to the slice that holds the
// values of a data.Field, so that the Arrow codec can copy whole columns without exporting the
// vector types of package data.
//
// It cannot import package data, which imports it, so it uses any for the field.
package fieldvalues

// Slice returns a pointer to the slice that holds the values of field, which must be a
// *data.Field. The pointer has the slice type of the field type: *[]int8 for an int8 field,
// *[]*int8 for a nullable int8 field, and so on, with *[]data.EnumItemIndex and
// *[]*data.EnumItemIndex for enum fields. Appending through the pointer appends to the field.
//
// Package data sets Slice when it is initialized.
var Slice func(field any) any
