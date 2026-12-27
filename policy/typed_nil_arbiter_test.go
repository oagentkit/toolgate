package policy

import (
	"context"
	"testing"
)

type typedNilArbiter struct{}

func (*typedNilArbiter) Arbitrate(context.Context, Op) (Verdict, string, error) {
	return VerdictAuto, "typed-nil", nil
}

// NewGate 收到 typed-nil Arbiter（接口非 nil、持有 nil 指针）时按「未配置
// 仲裁器」处置：灰区规则 fail-safe 升人审，不得在 Arbitrate 上 panic。
func TestNewGateTypedNilArbiterFailsSafe(t *testing.T) {
	var a *typedNilArbiter
	d := grayGate(a).Decide(context.Background(), Op{Type: OpPlanSubmit, Mode: ModeAuto, Risk: 1})
	if d.Verdict != VerdictNeedHuman {
		t.Fatalf("typed-nil 仲裁器应按未配置 fail-safe 升人审，实得 %+v", d)
	}
	if d.Decider == DeciderLLM {
		t.Fatalf("不得记成 LLM 仲裁：%+v", d)
	}
}
