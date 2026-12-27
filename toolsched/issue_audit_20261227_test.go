package toolsched

import (
	"context"
	"errors"
	"testing"

	"github.com/oekit/concurrency/async"
)

// runGuarded 的 panic 收编必须保留 *async.PanicError 的类型与栈（审计
// 2026-12-11 遗留：旧实现用 %v 只留 Value，errors.As 取不到类型与 Stack）。
func TestExecutePanicErrorPreservesTypeAndStack(t *testing.T) {
	s := &Scheduler{}
	res := s.Execute(context.Background(), []Task{
		{Call: Call{ID: "1", Name: "boom"}, Run: func(context.Context) (string, error) {
			panic("boom payload")
		}},
	})
	var pe *async.PanicError
	if !errors.As(res[0].Err, &pe) {
		t.Fatalf("Result.Err 应可 errors.As 取到 *async.PanicError，实得 %T: %v", res[0].Err, res[0].Err)
	}
	if pe.Value != "boom payload" {
		t.Fatalf("PanicError.Value 应保留原始 panic 值，实得 %v", pe.Value)
	}
	if len(pe.Stack) == 0 {
		t.Fatal("PanicError.Stack 应保留 panic 栈，实得空")
	}
}
