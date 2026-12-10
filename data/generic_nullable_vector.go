package data

// nullableGenericVector is the vector of a nullable field: a nil element is a null value.
type nullableGenericVector[T vectorValue] []*T

func newNullableGenericVector[T vectorValue](n int) *nullableGenericVector[T] {
	v := nullableGenericVector[T](make([]*T, n))
	return &v
}

func newNullableGenericVectorWithValues[T vectorValue](s []*T) *nullableGenericVector[T] {
	v := make(nullableGenericVector[T], len(s))
	copy(v, s)
	return &v
}

func (v *nullableGenericVector[T]) Set(idx int, i any) {
	if i == nil {
		(*v)[idx] = nil
		return
	}
	(*v)[idx] = i.(*T)
}

func (v *nullableGenericVector[T]) SetConcrete(idx int, i any) {
	val := i.(T)
	(*v)[idx] = &val
}

func (v *nullableGenericVector[T]) Append(i any) {
	if i == nil {
		*v = append(*v, nil)
		return
	}
	*v = append(*v, i.(*T))
}

func (v *nullableGenericVector[T]) NilAt(i int) bool {
	return (*v)[i] == nil
}

func (v *nullableGenericVector[T]) At(i int) any {
	return (*v)[i]
}

func (v *nullableGenericVector[T]) CopyAt(i int) any {
	if (*v)[i] == nil {
		var g *T
		return g
	}
	g := *(*v)[i]
	return &g
}

func (v *nullableGenericVector[T]) ConcreteAt(i int) (any, bool) {
	val := (*v)[i]
	if val == nil {
		var g T
		return g, false
	}
	return *val, true
}

func (v *nullableGenericVector[T]) PointerAt(i int) any {
	return &(*v)[i]
}

func (v *nullableGenericVector[T]) Len() int {
	return len(*v)
}

func (v *nullableGenericVector[T]) Cap() int {
	return cap(*v)
}

func (v *nullableGenericVector[T]) Type() FieldType {
	return vectorFieldType(v)
}

func (v *nullableGenericVector[T]) Extend(i int) {
	*v = append(*v, make([]*T, i)...)
}

// Grow reserves capacity for at least n additional elements without changing
// the vector's length. It is a no-op if the existing capacity already fits.
func (v *nullableGenericVector[T]) Grow(n int) {
	if n <= 0 || cap(*v)-len(*v) >= n {
		return
	}
	grown := make([]*T, len(*v), len(*v)+n)
	copy(grown, *v)
	*v = grown
}

func (v *nullableGenericVector[T]) Insert(i int, val any) {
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

func (v *nullableGenericVector[T]) Delete(i int) {
	*v = append((*v)[:i], (*v)[i+1:]...)
}

// Clear sets the length to zero, but keeps the same capacity.
func (v *nullableGenericVector[T]) Clear() {
	*v = (*v)[:0]
}

func (v *nullableGenericVector[T]) slice() any {
	return (*[]*T)(v)
}
