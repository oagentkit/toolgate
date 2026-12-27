package policy

import (
	"context"
	"testing"

	"github.com/oagentkit/guardx/invoke"
)

// WithMutatingClassifier(nil) 应与「未提供分类器」等价——装配处的空函数值
// 不得在每次判定时 nil 解引用 panic（审计 2026-12-11 遗留：包装闭包恒非 nil，
// 判定环跳过 cfg.classifyMutating != nil 的守卫后直接调用 nil classify）。
func TestStageNilMutatingClassifierNoPanic(t *testing.T) {
	hits := 0
	c := chainWith(t, Stage(NewGate(nil, nil),
		Op{Type: OpToolCall, Mode: ModeConfirm, Tool: "read_logs", Mutating: Mutating(false)},
		nil, WithMutatingClassifier(nil)), &hits)
	if _, err := c.Do(context.Background(), invoke.Call{Name: "read_logs"}); err != nil {
		t.Fatalf("nil 分类器应等价未提供（模板显式非变更仍放行），实得 %v", err)
	}
	if hits != 1 {
		t.Fatalf("放行后应触达执行体一次，实得 %d", hits)
	}
}
