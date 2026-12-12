package toolprior

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// nilCtx 显式的 nil ctx。
//
// 绕开 staticcheck SA1012（「do not pass a nil Context」）——本组用例要测的恰恰
// 是「调用方传了 nil ctx」这件事，那条告警在这里是误报：被测对象就是要证明
// 公开 API 遇 nil ctx 不崩。
var nilCtx context.Context

// ctxRecordingTool 记录 Info 收到的 ctx：nil ctx 的兜底判据要看两件事——
// 不 panic，且传给工具的 ctx 非 nil（工具侧常按 ctx 取 trace/超时，拿到 nil
// 会二次崩溃）。
type ctxRecordingTool struct {
	*fakeTool
	got context.Context
}

func (c *ctxRecordingTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	c.got = ctx
	return c.fakeTool.Info(ctx)
}

// TestOrderedNilCtxDoesNotPanic 公开 API Ordered 遇 nil ctx 不得崩溃。
//
// 此前 Table.sortedEntries 无条件 context.WithoutCancel(ctx)，而标准库实现对
// nil 父 ctx 直接 panic（"cannot create context from nil parent"）——宿主把 nil
// ctx 传进来（配置缺失、默认值未填）就会在**读工具表**这条只读路径上崩掉。
//
// 出处：2026-12-11 全矩阵只读体检（audit-2026-12-11.md）§toolprior 条。
func TestOrderedNilCtxDoesNotPanic(t *testing.T) {
	rec := &ctxRecordingTool{fakeTool: &fakeTool{name: "alpha"}}
	table := NewTable().Add(Entry{Tool: rec, Priority: PriorityCore})

	got := table.Ordered(nilCtx)
	if len(got) != 1 {
		t.Fatalf("nil ctx 下 Ordered 应照常返回 1 个工具，实得 %d", len(got))
	}
	if rec.got == nil {
		t.Fatal("传给工具 Info 的 ctx 不得为 nil：工具侧常按 ctx 取 trace/超时，拿到 nil 会二次崩溃")
	}
}

// TestStrategyPromptNilCtxDoesNotPanic 同上，提示词入口（与 Ordered 共用
// 同一份视图，两个入口都得站得住）。
func TestStrategyPromptNilCtxDoesNotPanic(t *testing.T) {
	rec := &ctxRecordingTool{fakeTool: &fakeTool{name: "alpha"}}
	table := NewTable().Add(Entry{Tool: rec, Priority: PriorityCore})

	prompt := table.StrategyPrompt(nilCtx)
	if !strings.Contains(prompt, "alpha") {
		t.Fatalf("nil ctx 下提示词应照常渲染工具名，实得 %s", prompt)
	}
	if rec.got == nil {
		t.Fatal("传给工具 Info 的 ctx 不得为 nil")
	}
}
