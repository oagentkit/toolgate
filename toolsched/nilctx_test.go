package toolsched

import (
	"context"
	"testing"
)

// nilCtx 显式的 nil ctx。
//
// 绕开 staticcheck SA1012（「do not pass a nil Context」）——本组用例要测的恰恰
// 是「调用方传了 nil ctx」这件事，那条告警在这里是误报：被测对象就是要证明
// 公开 API 遇 nil ctx 不崩。
var nilCtx context.Context

// TestExecuteNilCtxDoesNotPanic 公开 API Execute 遇 nil ctx 不得崩溃（toolgate#216）。
//
// 此前 Execute 把 nil ctx 原样塞进 runner，launchMore 读 r.ctx.Err() 直接
// nil 接口方法调用 SIGSEGV；同仓 toolprior 已按 context.Background() 兜底并钉住。
// nil ctx 的语义就是「没有 ctx」⇒ 按 Background 处置，且传给 Task.Run 的 ctx
// 必须非 nil（工具侧常按 ctx 取 trace/超时，拿到 nil 会二次崩溃）。
func TestExecuteNilCtxDoesNotPanic(t *testing.T) {
	s := &Scheduler{MaxConcurrency: 2}
	var ran []string
	var sawCtx []context.Context
	tasks := []Task{
		{Call: Call{ID: "a"}, Run: func(ctx context.Context) (string, error) {
			ran = append(ran, "a")
			sawCtx = append(sawCtx, ctx)
			return "ok-a", nil
		}},
		{Call: Call{ID: "b", DependsOn: []string{"a"}}, Run: func(ctx context.Context) (string, error) {
			ran = append(ran, "b")
			sawCtx = append(sawCtx, ctx)
			return "ok-b", nil
		}},
	}

	res := s.Execute(nilCtx, tasks)
	if len(res) != 2 {
		t.Fatalf("结果应按输入序返回 2 条，实得 %d：%+v", len(res), res)
	}
	for i, want := range []string{"ok-a", "ok-b"} {
		if res[i].Err != nil || res[i].Skipped || res[i].Output != want {
			t.Fatalf("第 %d 条应正常执行并得 %q，实得 %+v", i, want, res[i])
		}
	}
	if len(ran) != 2 || len(sawCtx) != 2 {
		t.Fatalf("两个任务都应执行（ran=%v，ctx 记录 %d 条）", ran, len(sawCtx))
	}
	for i, ctx := range sawCtx {
		if ctx == nil {
			t.Fatalf("第 %d 个任务拿到的 ctx 不得为 nil：工具侧常按 ctx 取 trace/超时，拿到 nil 会二次崩溃", i)
		}
	}
}
