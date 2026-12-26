// issue_215_test.go —— 「判谁跑谁」预算维度回归（oagentkit/toolgate#215）。
//
// Managed.Check 此前只按实际执行的 m.Inner 复核了档位与出口两维度，漏了预算：
// 包级 Check 的 registry.Resolve 可以选中登记簿里**另一个**能兑现预算的更强后端
// 而放行，但 Exec 恒委派 m.Inner——Inner 兜不住的预算项（典型：进程内后端不兑现
// MaxMemory）被静默忽略，预算应 fail-closed 却 fail-open。
package gatecheck

import (
	"context"
	"testing"

	"github.com/oagentkit/guardx/sandbox"
	"github.com/oagentkit/toolgate/policy"
)

// budgetInnerProvider 不实现 sandbox.Capable 的进程内后端：按缺省语义只兑现
// 基本三闸、不兑现内存（sandbox.SupportsBasic）。
type budgetInnerProvider struct {
	calls     int
	sawBudget sandbox.Budget
}

func (p *budgetInnerProvider) ID() string           { return "budget-inner" }
func (p *budgetInnerProvider) Level() sandbox.Level { return sandbox.LevelProcess }
func (p *budgetInnerProvider) Exec(_ context.Context, req sandbox.Request) (sandbox.Outcome, error) {
	p.calls++
	p.sawBudget = req.Budget
	return sandbox.Outcome{OK: true, Value: "ran-on-inner"}, nil
}

// budgetCapableProvider 实现 sandbox.Capable 的后端；supports 为 nil 时兑现全部
// 预算项（sandbox.SupportsAll）。calls 记录实际执行次数（强后端不应被委派）。
type budgetCapableProvider struct {
	id       string
	level    sandbox.Level
	calls    int
	supports sandbox.CapableFunc
}

func (p *budgetCapableProvider) ID() string           { return p.id }
func (p *budgetCapableProvider) Level() sandbox.Level { return p.level }
func (p *budgetCapableProvider) Supports(b sandbox.Budget) bool {
	if p.supports != nil {
		return p.supports(b)
	}
	return sandbox.SupportsAll(b)
}
func (p *budgetCapableProvider) Exec(context.Context, sandbox.Request) (sandbox.Outcome, error) {
	p.calls++
	return sandbox.Outcome{OK: true, Value: "ran-on-strong"}, nil
}

// TestManagedBudgetJudgedOnInner 主场景（issue #215 探针）：登记簿里有能兑现
// MaxMemory 的更强后端，Inner 是兜不住内存的进程内后端。Resolve 选中强后端
// ⇒ 包级 Check 放行；但执行恒发生在 Inner 上 ⇒ Managed.Check 必须按 Inner
// 复核预算并判 level_short（fail-closed），Exec 不得委派。
func TestManagedBudgetJudgedOnInner(t *testing.T) {
	inner := &budgetInnerProvider{}
	strong := &budgetCapableProvider{id: "budget-strong", level: sandbox.LevelOS}
	op := policy.Op{Type: policy.OpToolCall, Mutating: policy.Mutating(false)}
	reqBudget := sandbox.Budget{MaxMemory: 1 << 30}

	// 对照组：登记簿里只有 inner 时，Resolve 已因预算兜不住拒绝（fail-closed）。
	control := NewManaged(inner, gateOf(policy.VerdictAuto), registryOfProviders(inner), sandbox.LevelNone)
	control.OpFunc = autoOp
	if d := control.Check(context.Background(), Request{Op: op, Budget: reqBudget}); d.Outcome != OutcomeLevelShort {
		t.Fatalf("对照组（无 strong 后端）应判 level_short（实得 %v：%s）", d.Outcome, d.Reason)
	}

	// 缺陷场景：加一个与本次执行无关、能兑现预算的更强后端。
	m := NewManaged(inner, gateOf(policy.VerdictAuto),
		registryOfProviders(inner, strong), sandbox.LevelNone)
	m.OpFunc = autoOp

	d := m.Check(context.Background(), Request{Op: op, Budget: reqBudget})
	if d.Outcome != OutcomeLevelShort {
		t.Fatalf("预算维度必须判在实际执行的后端上（实得 %v：%s）", d.Outcome, d.Reason)
	}
	if inner.calls != 0 || strong.calls != 0 {
		t.Fatalf("判据不通过 ⇒ 内层与强后端都不得执行（inner=%d strong=%d）", inner.calls, strong.calls)
	}

	_, err := m.Exec(context.Background(), sandbox.Request{Program: "p", Budget: reqBudget})
	if err == nil {
		t.Fatal("预算兜不住时 Exec 不得委派执行")
	}
	if inner.calls != 0 || strong.calls != 0 {
		t.Fatalf("Exec 判不过 ⇒ 两侧都不执行（inner=%d strong=%d）", inner.calls, strong.calls)
	}
}

// TestManagedBudgetInnerCapableSatisfiesProceeds Inner 自身实现 Capable 且兑现
// 所要求的预算 ⇒ 正常放行并委派给 Inner（复核不误伤合法装配）。
func TestManagedBudgetInnerCapableSatisfiesProceeds(t *testing.T) {
	inner := &budgetCapableProvider{id: "budget-inner-capable", level: sandbox.LevelProcess}
	strong := &budgetCapableProvider{id: "budget-strong", level: sandbox.LevelOS}
	m := NewManaged(inner, gateOf(policy.VerdictAuto),
		registryOfProviders(inner, strong), sandbox.LevelNone)
	m.OpFunc = autoOp

	reqBudget := sandbox.Budget{MaxMemory: 1 << 30}
	d := m.Check(context.Background(), Request{
		Op:     policy.Op{Type: policy.OpToolCall, Mutating: policy.Mutating(false)},
		Budget: reqBudget,
	})
	if d.Outcome != OutcomeProceed {
		t.Fatalf("Inner 自身兑现预算要求时应放行（实得 %v：%s）", d.Outcome, d.Reason)
	}
	if _, err := m.Exec(context.Background(), sandbox.Request{Program: "p", Budget: reqBudget}); err != nil {
		t.Fatalf("Exec 应委派执行：%v", err)
	}
	if inner.calls != 1 {
		t.Fatalf("内层应恰好执行一次（实得 %d）", inner.calls)
	}
	if strong.calls != 0 {
		t.Fatalf("登记簿里更强的后端只是判定依据、不应被执行（实得 %d 次）", strong.calls)
	}
}

// TestManagedBudgetUnsupportedItemJudgedOnInner 预算项不止 MaxMemory：Inner
// 显式声明兜不住某一项（此处 MaxCalls）时同样按 Inner 复核并 fail-closed。
func TestManagedBudgetUnsupportedItemJudgedOnInner(t *testing.T) {
	inner := &budgetCapableProvider{
		id:    "budget-inner-no-calls",
		level: sandbox.LevelProcess,
		supports: func(b sandbox.Budget) bool {
			return b.MaxCalls <= 0 // 自称只兜不住调用数上限
		},
	}
	strong := &budgetCapableProvider{id: "budget-strong-all", level: sandbox.LevelOS}
	m := NewManaged(inner, gateOf(policy.VerdictAuto),
		registryOfProviders(inner, strong), sandbox.LevelNone)
	m.OpFunc = autoOp

	d := m.Check(context.Background(), Request{
		Op:     policy.Op{Type: policy.OpToolCall, Mutating: policy.Mutating(false)},
		Budget: sandbox.Budget{MaxCalls: 5},
	})
	if d.Outcome != OutcomeLevelShort {
		t.Fatalf("Inner 兜不住的预算项应判 level_short（实得 %v：%s）", d.Outcome, d.Reason)
	}
	if _, err := m.Exec(context.Background(), sandbox.Request{Program: "p", Budget: sandbox.Budget{MaxCalls: 5}}); err == nil {
		t.Fatal("预算兜不住时 Exec 不得委派执行")
	}
	if inner.calls != 0 || strong.calls != 0 {
		t.Fatalf("判据不通过 ⇒ 内层与强后端都不得执行（inner=%d strong=%d）", inner.calls, strong.calls)
	}
}
