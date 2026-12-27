package policy

import "reflect"

// isNilValue 接口值的 nil 判定（含包装在接口里的 typed-nil 指针）：只判
// a == nil 会放行 typed-nil Arbiter，随后在 Arbitrate 上 nil 解引用 panic；
// typed-nil 与未配置同口径（灰区 fail-safe 升人审）。
func isNilValue(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface, reflect.Func:
		return rv.IsNil()
	}
	return false
}
