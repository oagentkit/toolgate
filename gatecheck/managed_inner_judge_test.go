// managed_inner_judge_test.go —— 「判谁跑谁」回归：受管后端的档位/出口判据
// 必须判在**实际执行的后端**（m.Inner）上。
//
// 此前包级 Check 的两维度判在 registry.Resolve 选出的后端上——同级多后端
// 登记时它可以是另一个对象（Resolve 取登记序首个满足者），而 Exec 恒执行
// m.Inner ⇒ 判 A 跑 B：策略「只经代理/禁网」在真实执行面上未兑现，报告里
// 却显示已同意。
package gatecheck

import (
	"context"
	"testing"

	"github.com/oagentkit/guardx/sandbox"
	"github.com/oagentkit/toolgate/policy"
)

// autoOp 审批层确定性放行的 op 映射（变更标记显式声明，不走 fail-safe 升审）。
func autoOp(string, sandbox.Budget) policy.Op {
	return policy.Op{Type: policy.OpToolCall, Mutating: policy.Mutating(false)}
}

// judgeProvider 可指定 ID 的出口声明后端（登记簿要求 ID 唯一，同级双后端
// 用例需要两个不同 ID 的声明者）。
type judgeProvider struct {
	id    string
	level sandbox.Level
	mode  sandbox.EgressMode
}

func (p judgeProvider) ID() string           { return p.id }
func (p judgeProvider) Level() sandbox.Level { return p.level }
func (p judgeProvider) Exec(context.Context, sandbox.Request) (sandbox.Outcome, error) {
	return sandbox.Outcome{OK: true}, nil
}
func (p judgeProvider) Egress() sandbox.EgressMode { return p.mode }

// judgeCountingProvider 可指定 ID 的「出口声明 + 执行计数」后端：作 Inner 时
// 既能声明兑现能力又能数自己被执行了几次。
type judgeCountingProvider struct {
	id    string
	level sandbox.Level
	mode  sandbox.EgressMode
	calls *int
}

func (p judgeCountingProvider) ID() string           { return p.id }
func (p judgeCountingProvider) Level() sandbox.Level { return p.level }
func (p judgeCountingProvider) Exec(context.Context, sandbox.Request) (sandbox.Outcome, error) {
	*p.calls++
	return sandbox.Outcome{OK: true}, nil
}
func (p judgeCountingProvider) Egress() sandbox.EgressMode { return p.mode }

// registryOfProviders 按给定顺序登记后端（Resolve 在同级满足者中取**登记序
// 首个**——本文件用例依赖这个平局规则构造「判 A 跑 B」场景）。
func registryOfProviders(ps ...sandbox.Provider) *sandbox.Registry {
	reg := sandbox.NewRegistry()
	for _, p := range ps {
		if err := reg.Register(p); err != nil {
			panic(err)
		}
	}
	return reg
}

// TestManagedExecEgressJudgedOnInner 主场景（审计发现）：登记簿先登记**声明了
// 禁网能力**的 A、再登记沉默的 B（= Inner）；装配钉死 ModeDenied。
// 修复前：出口判据判在 A 上 ⇒ Proceed ⇒ B 无出口强制地执行。
// 修复后：对 Inner 复核 ⇒ egress_short ⇒ 不委派。
func TestManagedExecEgressJudgedOnInner(t *testing.T) {
	calls := 0
	inner := countingProvider{level: sandbox.LevelProcess, calls: &calls}
	m := NewManaged(inner, gateOf(policy.VerdictAuto),
		registryOfProviders(
			judgeProvider{id: "egress-a", level: sandbox.LevelProcess, mode: sandbox.EgressDenied}, // A：先登记
			fakeProvider{level: sandbox.LevelProcess},                                              // B=Inner：沉默
		), sandbox.LevelNone)
	m.Egress = sandbox.EgressSpec{Mode: sandbox.EgressDenied}
	m.OpFunc = autoOp

	d := m.Check(context.Background(), Request{Op: policy.Op{Type: policy.OpToolCall, Mutating: policy.Mutating(false)}})
	if d.Outcome != OutcomeEgressShort {
		t.Fatalf("出口策略必须判在实际执行的后端上（实得 %v：%s）", d.Outcome, d.Reason)
	}
	_, err := m.Exec(context.Background(), sandbox.Request{Program: "print(1)"})
	if err == nil {
		t.Fatal("判据不通过 ⇒ Exec 不得委派")
	}
	if calls != 0 {
		t.Fatalf("内层后端一次都不跑（实得 %d 次）", calls)
	}
}

// TestManagedExecEgressInnerEnforcingProceeds 同级双后端且 Inner 自身声明
// 兑现能力 ⇒ 正常放行（复核不误伤合法装配）。
func TestManagedExecEgressInnerEnforcingProceeds(t *testing.T) {
	calls := 0
	inner := judgeCountingProvider{id: "egress-inner", level: sandbox.LevelProcess,
		mode: sandbox.EgressDenied, calls: &calls}
	m := NewManaged(inner, gateOf(policy.VerdictAuto),
		registryOfProviders(
			judgeProvider{id: "egress-a", level: sandbox.LevelProcess, mode: sandbox.EgressDenied},
			judgeProvider{id: "egress-b", level: sandbox.LevelProcess, mode: sandbox.EgressDenied}, // Inner 同样声明
		), sandbox.LevelNone)
	m.Egress = sandbox.EgressSpec{Mode: sandbox.EgressDenied}
	m.OpFunc = autoOp

	d := m.Check(context.Background(), Request{Op: policy.Op{Type: policy.OpToolCall, Mutating: policy.Mutating(false)}})
	if d.Outcome != OutcomeProceed {
		t.Fatalf("Inner 自身兑现出口要求时应放行（实得 %v：%s）", d.Outcome, d.Reason)
	}
	if _, err := m.Exec(context.Background(), sandbox.Request{Program: "print(1)"}); err != nil {
		t.Fatalf("Exec 应委派执行：%v", err)
	}
	if calls != 1 {
		t.Fatalf("内层应恰好执行一次（实得 %d）", calls)
	}
}

// TestManagedCheckLevelShortOnWeakerInner 档位维度同判谁跑谁：显式 MinLevel
// 高于 Inner 自报档位时，登记簿里存在更强后端不构成放行理由——执行恒发生在
// Inner 上。修复前：registry.Resolve 选到更强的后端 ⇒ Proceed ⇒ 跑弱 Inner。
func TestManagedCheckLevelShortOnWeakerInner(t *testing.T) {
	calls := 0
	inner := countingProvider{level: sandbox.LevelProcess, calls: &calls}
	m := NewManaged(inner, gateOf(policy.VerdictAuto),
		registryOfProviders(
			judgeProvider{id: "strong-os", level: sandbox.LevelOS, mode: sandbox.EgressDenied}, // 登记簿里有 OS 级
			fakeProvider{level: sandbox.LevelProcess},                                          // Inner 只有进程级
		), sandbox.LevelOS) // 显式要求 OS 级
	m.OpFunc = autoOp

	d := m.Check(context.Background(), Request{Op: policy.Op{Type: policy.OpToolCall, Mutating: policy.Mutating(false)}})
	if d.Outcome != OutcomeLevelShort {
		t.Fatalf("Inner 档位达不到要求应判 level_short（实得 %v：%s）", d.Outcome, d.Reason)
	}
	if calls != 0 {
		t.Fatalf("判据不通过 ⇒ 内层不跑（实得 %d）", calls)
	}
}
