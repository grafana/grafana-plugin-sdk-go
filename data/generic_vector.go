package data

import (
	"encoding/json"
	"time"
)

// vectorValue lists the element types a vector can hold. A nullable vector holds pointers to
// them.
type vectorValue interface {
	int8 | int16 | int32 | int64 |
		uint8 | uint16 | uint32 | uint64 |
		float32 | float64 |
		string | bool | time.Time | json.RawMessage | EnumItemIndex
}

// genericVector is the vector of a non-nullable field: its values are never nil.
type genericVector[T vectorValue] []T

func newGenericVector[T vectorValue](n int) *genericVector[T] {
	v := genericVector[T](make([]T, n))
	return &v
}

func newGenericVectorWithValues[T vectorValue](s []T) *genericVector[T] {
	v := make(genericVector[T], len(s))
	copy(v, s)
	return &v
}

func (v *genericVector[T]) Set(idx int, i any) {
	(*v)[idx] = i.(T)
}

func (v *genericVector[T]) SetConcrete(idx int, i any) {
	v.Set(idx, i)
}

func (v *genericVector[T]) Append(i any) {
	*v = append(*v, i.(T))
}

func (v *genericVector[T]) NilAt(_ int) bool {
	return false
}

func (v *genericVector[T]) At(i int) any {
	return (*v)[i]
}

func (v *genericVector[T]) PointerAt(i int) any {
	return &(*v)[i]
}

func (v *genericVector[T]) Len() int {
	return len(*v)
}

func (v *genericVector[T]) Cap() int {
	return cap(*v)
}

func (v *genericVector[T]) CopyAt(i int) any {
	return (*v)[i]
}

func (v *genericVector[T]) ConcreteAt(i int) (any, bool) {
	return (*v)[i], true
}

func (v *genericVector[T]) Type() FieldType {
	return vectorFieldType(v)
}

func (v *genericVector[T]) Extend(i int) {
	*v = append(*v, make([]T, i)...)
}

// Grow reserves capacity for at least n additional elements without changing
// the vector's length. It is a no-op if the existing capacity already fits.
func (v *genericVector[T]) Grow(n int) {
	if n <= 0 || cap(*v)-len(*v) >= n {
		return
	}
	grown := make([]T, len(*v), len(*v)+n)
	copy(grown, *v)
	*v = grown
}

// Clear sets the length to zero, but keeps the same capacity.
func (v *genericVector[T]) Clear() {
	*v = (*v)[:0]
}

func (v *genericVector[T]) Insert(i int, val any) {
	switch {
	case i < v.Len():
		v.Extend(1)
		copy((*v)[i+1:], (*v)[i:])
		v.Set(i, val)
	case i == v.Len():
		v.Append(val)
	case i > v.Len():
		panic("Invalid index; vector length should be greater or equal to that index")
	}
}

func (v *genericVector[T]) Delete(i int) {
	*v = append((*v)[:i], (*v)[i+1:]...)
}

func (v *genericVector[T]) slice() any {
	return (*[]T)(v)
}
