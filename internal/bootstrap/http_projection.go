package bootstrap

// 区分空值与空集合，避免改变 JSON 中的 null、[] 和 {}。
func projectPointer[A, B any](v *A, convert func(A) B) *B {
	if v == nil {
		return nil
	}
	result := convert(*v)
	return &result
}
func projectSlice[A, B any](v []A, convert func(A) B) []B {
	if v == nil {
		return nil
	}
	result := make([]B, len(v))
	for i, item := range v {
		result[i] = convert(item)
	}
	return result
}
