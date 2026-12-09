// Package arrow encodes and decodes data frames as Apache Arrow.
//
// Arrow is off by default in v3: a plugin sends JSON frames unless it imports this package.
// The arrow functions of v0's data package move here, so plugins that do not use arrow do
// not link it.
//
// This package is a placeholder in the v3 layout. It is EXPERIMENTAL and will change.
package arrow
