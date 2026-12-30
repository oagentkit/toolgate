package toolprior

import "testing"

// Table.Add 对 typed-nil Tool（接口非 nil、持有 nil 指针）必须与 nil 同口径
// 在注册期 panic，不得放行到首读 Info 时解引用 panic。
func TestTableAddRejectsTypedNilTool(t *testing.T) {
	var ft *fakeTool
	defer func() {
		if recover() == nil {
			t.Fatal("typed-nil Entry.Tool 必须在注册期 panic")
		}
	}()
	NewTable().Add(Entry{Tool: ft, Priority: PriorityCore})
}
