// Package policy 操作审计门：多种会话执行策略模式（confirm/auto/plan/full）下的
// 统一操作裁决——每个操作必过、三值裁决、全程留痕。模式改变的是裁决策略，不是移除
// 审计点；红线（变异工具拒绝、高危恒人审）硬编码，任何模式不可绕过。
//
// 裁决分层：红线（变异工具拒绝，独立于规则链前置硬判，oagentkit/toolgate#71——
// 例外规则/仲裁插件面前无例外）→ 例外规则（Policy.Rules，首个命中即胜）→
// 模式×风险矩阵 → 兜底 need_human（未知形态 fail-safe）。灰区可挂 Arbiter 仲裁
// 插件，失败/非法输出一律 fail-safe 升人审——「只升不降」在 fail-safe 方向恒成立。
// 工具调用面的装饰器见 AuditGate。
//
// 沉淀自 bianque engine/policy（v0.9.6）：领域包 yaml 路径约定改为显式入参
// （LoadOverrides path），其余原样。
package policy

import (
	"context"
	"fmt"
	"slices"
)

// Mode 会话执行策略模式。
type Mode string

const (
	ModeConfirm Mode = "confirm" // 变更前确认（缺省；=存量行为）
	ModeAuto    Mode = "auto"    // 低风险（≤auto_max_risk）系统代批
	ModePlan    Mode = "plan"    // 计划模式：方案只审不执行
	ModeFull    Mode = "full"    // 完全访问：≤full_max_risk 代批（最高危恒人工双确认）
)

// modes 合法模式全集（Normalize/ValidMode 共用单一事实源，新增模式只改这里与常量）。
var modes = map[Mode]bool{
	ModeConfirm: true, ModeAuto: true, ModePlan: true, ModeFull: true,
}

// Normalize 归一：空/非法一律回落 confirm。非法值在 API 入口已被 400 拦截
// （ValidMode），这里是纵深兜底——审计门不允许因模式脏值放大权限。
func Normalize(s string) Mode {
	if modes[Mode(s)] {
		return Mode(s)
	}
	return ModeConfirm
}

// ValidMode API 入参严格校验（空串返回 false，由调用方走缺省档）。
func ValidMode(s string) bool {
	return modes[Mode(s)]
}

// Verdict 裁决值：三值裁决 + 两个过程值。plan_only=降级为仅提审（矩阵 plan
// 模式与例外规则均可产出，oagentkit/toolgate#54）；unknown=灰区待仲裁（仅例外
// 规则可写——裁决面要么经仲裁收敛为三值、要么 fail-safe 升人审，从不原样返回）。
type Verdict string

const (
	VerdictAuto      Verdict = "auto_proceed"
	VerdictNeedHuman Verdict = "need_human"
	VerdictDeny      Verdict = "deny"
	VerdictPlanOnly  Verdict = "plan_only"
	VerdictUnknown   Verdict = "unknown"
)

// OpType 操作类型：工具调用面 / 确定性执行面 / 方案提审面。
type OpType string

const (
	OpToolCall    OpType = "tool_call"    // LLM ReAct 采集面单次工具调用
	OpExecuteStep OpType = "execute_step" // 已批准方案的确定性执行步骤（审批上游把关，审计复读）
	OpPlanSubmit  OpType = "plan_submit"  // 执行类方案提审（风险等级驱动）
)

// Decider 裁决者（审计「这次放行是谁裁的」）：human 仅审批闸固有语义，gate 不产生。
type Decider string

const (
	DeciderRule   Decider = "rule"          // 规则/矩阵
	DeciderLLM    Decider = "llm"           // 灰区仲裁插件
	DeciderHuman  Decider = "human"         // 人工审批
	DeciderSystem Decider = "system_policy" // 策略代批（审批单 decided_by 同值）
)

// Mutating 返回指向 b 的指针，供在 Op / Rule 字面量里内联填写变更标记：
// `Op{..., Mutating: policy.Mutating(true)}`。变更标记是三态（见 Op.Mutating），
// 裸 bool 的零值陷阱是本字段改成指针的原因（oagentkit/toolgate#85）。
func Mutating(b bool) *bool { return &b }

// Op 一次待裁决操作。
type Op struct {
	Type OpType
	Mode Mode
	Tool string // 工具名（tool_call/execute_step）
	Risk int    // 1-4（plan_submit）；0=未评级
	// Mutating 变更类标记：工具名命中变异动词段（agentrun.IsMutatingTool）。
	// **三态**（oagentkit/toolgate#85）：true=变更类（红线 deny）；false=调用方
	// 显式声明非变更（正常裁决链）；nil=未标记——门自身无法从工具名判定变更性
	// （动词表在调用方侧），nil 时的正确语义是「未知」而非「非变更」：
	// fail-safe 升人审。此前是裸 bool，零值 false 让「漏填」恒等于「声明非变更」，
	// 变更类工具的拒绝红线依赖调用方纪律——漏填即 auto_proceed 放行，
	// 且审计谎报「白名单内只读采集工具」。构造用 Mutating(true/false) 内联。
	Mutating *bool
}

// Decision 裁决结果（审计事件 payload 的语义源）。
type Decision struct {
	Verdict Verdict
	Decider Decider
	RuleID  string
	Reason  string
}

// Policy 策略表：代批阈值 + 例外规则。yaml 外置（LoadOverrides，缺文件用
// DefaultPolicy 基座；解析失败 fail-fast）。
type Policy struct {
	AutoMaxRisk int    `yaml:"auto_max_risk"`
	FullMaxRisk int    `yaml:"full_max_risk"`
	Rules       []Rule `yaml:"rules"`
}

// Rule 例外规则（首个命中即裁决，优先于矩阵层）。
type Rule struct {
	ID       string   `yaml:"id"`
	OpTypes  []string `yaml:"op_types"` // 空=全部操作类型
	Tools    []string `yaml:"tools"`    // 工具名精确匹配；空=不限
	MinRisk  int      `yaml:"min_risk"` // 含（对 plan_submit 的 Risk 生效；0=不限）
	MaxRisk  int      `yaml:"max_risk"` // 含；0=不限
	Mutating *bool    `yaml:"mutating"` // nil=不限
	Verdict  Verdict  `yaml:"verdict"`  // auto_proceed|need_human|deny|plan_only|unknown
	Reason   string   `yaml:"reason"`
}

func (r Rule) matches(op Op) bool {
	if len(r.OpTypes) > 0 && !slices.Contains(r.OpTypes, string(op.Type)) {
		return false
	}
	if len(r.Tools) > 0 && !slices.Contains(r.Tools, op.Tool) {
		return false
	}
	if r.MinRisk > 0 && op.Risk < r.MinRisk {
		return false
	}
	if r.MaxRisk > 0 && op.Risk > r.MaxRisk {
		return false
	}
	// 未评级（Risk=0）的方案不得被代批类规则命中（oagentkit/toolgate#99）：
	// Risk 字段语义面是 plan_submit（1-4；0=未评级），Risk=0 落进 max_risk
	// 规则的 [0,MaxRisk] 区间时，「未评级不代批」的 fail-closed 不变量被
	// 规则面静默击穿（裁决序规则先于矩阵，矩阵面 `op.Risk >= 1` 的同口径
	// 防线到不了）。代批=系统为风险背书，风险未知的方案不得代批——与矩阵面
	// >= 1 同一不变量，两面一个口径。tool_call 面的 Risk 恒 0（不适用），
	// 不在本条约束内。
	if op.Type == OpPlanSubmit && r.Verdict == VerdictAuto && op.Risk == 0 {
		return false
	}
	// 变更标记过滤（oagentkit/toolgate#85）：规则指定了 mutating 而操作未标记
	// （nil）时不命中——规则按「确实是变更类/确实是只读」裁量的前提不成立，
	// 不得放行规则（该操作随后走 fail-safe 段升人审）。
	if r.Mutating != nil && (op.Mutating == nil || *r.Mutating != *op.Mutating) {
		return false
	}
	return true
}

// Arbiter 灰区仲裁插件（可选）。契约：只允许返回 auto_proceed/need_human/deny；
// 失败或非法输出由 Gate fail-safe 升人审——「只升不降」在 fail-safe 方向恒成立。
type Arbiter interface {
	Arbitrate(ctx context.Context, op Op) (Verdict, string, error)
}

// Gate 操作审计门。Decide 只读 policy，并发安全，可放工具调用热路径。
type Gate struct {
	policy  *Policy
	arbiter Arbiter
}

// NewGate 构造；p 为 nil 用内置基座。a 为 nil 或 typed-nil（接口非 nil、
// 持有 nil 指针）时按「未配置仲裁器」处置——灰区 fail-safe 升人审，而不是
// 在 Arbitrate 上 nil 解引用 panic。
func NewGate(p *Policy, a Arbiter) *Gate {
	if p == nil {
		p = DefaultPolicy()
	}
	if isNilValue(a) {
		a = nil
	}
	return &Gate{policy: p, arbiter: a}
}

// Decide 裁决：变更类红线（独立于规则链前置硬判，未标记 fail-safe 升人审）→
// 例外规则 → 矩阵层 → 兜底 need_human（未知形态 fail-safe）。
func (g *Gate) Decide(ctx context.Context, op Op) Decision {
	// 红线前置、独立于规则裁决链（oagentkit/toolgate#71）：裁决序曾是「例外规则
	// 首个命中即胜 → 矩阵层」，矩阵层的 mutating_tool_guard 只在零规则命中时可达——
	// 一条缺省语义合法的宽松规则（如 {max_risk: 2, verdict: auto_proceed}，未写
	// op_types/mutating）对 Risk=0 的变异工具调用恒命中并放行，「任何模式不可绕过」
	// 的硬不变量被击穿，审计还把越权放行记成规则裁决（Decider=rule、RuleID=规则 id）。
	// 红线面前无例外：判定移出规则链，例外规则/仲裁插件无论产出什么都到不了这里；
	// 审计 RuleID 如实标 mutating_tool_guard，不再谎报成规则裁量。
	//
	// 输入三态（oagentkit/toolgate#85）：红线唯一的输入是 Op.Mutating，而它是
	// 调用方填写的标记——裸 bool 时代零值 false 让「漏填」恒等于「声明非变更」，
	// 红线对构造路径的完整性毫无约束力（漏填/拼错字段/某条路径绕开 = 静默放行）。
	// 指针三态把「未知」变成独立档位：nil fail-safe 升人审（与未知操作类型同一
	// 口径），红线只在显式 true 时触发、放行只在显式 false 时发生——默认方向
	// 从 fail-open 改成 fail-closed。
	if op.Type == OpToolCall {
		switch {
		case op.Mutating == nil:
			return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: "mutating_unclassified",
				Reason: "变更标记未设置（Mutating=nil）：门无法从工具名判定变更性，不得默认按非变更放行，fail-safe 升人审（#85）"}
		case *op.Mutating:
			return Decision{Verdict: VerdictDeny, Decider: DeciderRule, RuleID: "mutating_tool_guard",
				Reason: "采集面工具命中变异动词段：变更必须走方案审批面，LLM 自主变异调用一律拒绝（任何模式；红线面前例外规则不可豁免，#71）"}
		}
	}
	for _, r := range g.policy.Rules {
		if !r.matches(op) {
			continue
		}
		switch {
		case r.Verdict == VerdictUnknown:
			// 灰区：走仲裁路径（原语义）
		case isValidVerdict(r.Verdict):
			return Decision{Verdict: r.Verdict, Decider: DeciderRule, RuleID: r.ID, Reason: r.Reason}
		default:
			// 非法 verdict（漏写/拼错的 yaml 规则）：fail-safe 升人审——
			// 此前原样透传且 toolgate 只判 deny，一切非 deny 值都放行（C 级）
			return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: r.ID,
				Reason: "规则 verdict 非法（" + string(r.Verdict) + "），fail-safe 升人审: " + r.Reason}
		}
		if g.arbiter == nil {
			return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: r.ID,
				Reason: "灰区规则命中且未配置仲裁器，fail-safe 升人审: " + r.Reason}
		}
		v, reason, err := g.arbiter.Arbitrate(ctx, op)
		if err != nil {
			return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: r.ID,
				Reason: fmt.Sprintf("仲裁失败（%v），fail-safe 升人审", err)}
		}
		if v != VerdictAuto && v != VerdictNeedHuman && v != VerdictDeny {
			return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: r.ID, Reason: "仲裁输出非法，fail-safe 升人审"}
		}
		// 未评级（Risk=0）的方案不得被仲裁面代批（oagentkit/toolgate#132）：
		// #99 的守卫只堵了规则面（Rule.matches），unknown 规则走仲裁的返回值
		// 没有同款守卫——仲裁器回 auto_proceed 时未评级方案直接代批，「未评级
		// 不代批」在规则面/矩阵面之外的第三面被绕过。仲裁器通常是 LLM 插件而非
		// 人，其 auto 即系统代批：代批=系统为风险背书，风险未知的方案不得代批
		// ——三面一个口径。
		if v == VerdictAuto && op.Type == OpPlanSubmit && op.Risk == 0 {
			return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: r.ID,
				Reason: "未评级不代批（Risk=0），仲裁面与规则/矩阵面同口径 fail-closed: " + reason}
		}
		return Decision{Verdict: v, Decider: DeciderLLM, RuleID: r.ID, Reason: reason}
	}
	switch op.Type {
	case OpToolCall:
		// 变异工具已在红线前置段拒绝（#71）、未标记的已 fail-safe 升人审（#85）：
		// 走到这里的只剩**显式声明**非变更的采集调用。此前 RuleID 写
		// readonly_allowlist / 理由写「白名单内只读采集工具」——代码里并不存在
		// 任何白名单结构，真实依据只是「调用方显式声明了非变更」，审计说谎
		// （oagentkit/toolgate#85）：事后追责时审计者读到的是「白名单内」，
		// 事实是「有人为这次调用背书了非变更」。留痕必须与真实依据相符。
		// 别在此再加可被规则绕过的变异判断——红线只有 Decide 开头一处，
		// 两处各判各的迟早漂移（#40 教训）。
		return Decision{Verdict: VerdictAuto, Decider: DeciderRule, RuleID: "not_classified_as_mutating",
			Reason: "调用方显式声明非变更类（未命中变异标记），按只读采集调用放行"}
	case OpExecuteStep:
		if op.Mode == ModePlan {
			// plan 模式不可能存在已批准方案（plan_submit 恒 plan_only）——此模式
			// 下的 execute_step 必无上游审批，「审计复读」前提不成立（第九轮审计）
			return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule,
				RuleID: "plan_mode_no_exec", Reason: "计划模式不允许执行任何步骤"}
		}
		return Decision{Verdict: VerdictAuto, Decider: DeciderRule, RuleID: "approved_plan",
			Reason: "已批准方案的确定性执行步骤（审批+一次性凭据上游把关，此处审计复读）"}
	case OpPlanSubmit:
		return g.decidePlanSubmit(op)
	default:
		return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: "unknown_op", Reason: "未知操作类型，fail-safe 升人审"}
	}
}

// decidePlanSubmit 方案提审矩阵：模式×风险的代批范围裁决。
func (g *Gate) decidePlanSubmit(op Op) Decision {
	switch op.Mode {
	case ModePlan:
		return Decision{Verdict: VerdictPlanOnly, Decider: DeciderRule, RuleID: "plan_mode", Reason: "计划模式：方案只审不执行"}
	case ModeAuto:
		if op.Risk >= 1 && op.Risk <= g.policy.AutoMaxRisk {
			return Decision{Verdict: VerdictAuto, Decider: DeciderRule, RuleID: "auto_matrix",
				Reason: fmt.Sprintf("auto 模式：风险 L%d ≤ 代批上限 L%d，系统代批", op.Risk, g.policy.AutoMaxRisk)}
		}
		return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: "auto_matrix",
			Reason: fmt.Sprintf("auto 模式：风险 L%d 超代批上限 L%d，升人审", op.Risk, g.policy.AutoMaxRisk)}
	case ModeFull:
		if op.Risk >= 1 && op.Risk <= g.policy.FullMaxRisk {
			return Decision{Verdict: VerdictAuto, Decider: DeciderRule, RuleID: "full_matrix",
				Reason: fmt.Sprintf("full 模式：风险 L%d ≤ 代批上限 L%d，系统代批", op.Risk, g.policy.FullMaxRisk)}
		}
		return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: "full_matrix",
			Reason: fmt.Sprintf("full 模式：风险 L%d 超代批上限 L%d，升人审（最高危恒人工双确认）", op.Risk, g.policy.FullMaxRisk)}
	default: // confirm 与未归一模式
		return Decision{Verdict: VerdictNeedHuman, Decider: DeciderRule, RuleID: "confirm_default", Reason: "confirm 模式（缺省）：变更前人工审批"}
	}
}

// isValidVerdict 例外规则 verdict 合法域（第九轮审计 C 级：此前零校验，
// 漏写/拼错的 yaml verdict 原样透传，且 toolgate 只判 deny——一切非 deny
// 值都放行，fail-open）。plan_only 属合法域（oagentkit/toolgate#54）：它是
// Verdict 的合法过程值且 Verdict 注释承诺例外规则可产出——规则写 plan_only
// 表达「该操作降级为仅提审」，语义与 need_human（升人审）不同，把它当非法
// 值 fail-safe 会改写配置意图，审计理由还谎报「规则 verdict 非法」。
func isValidVerdict(v Verdict) bool {
	switch v {
	case VerdictAuto, VerdictNeedHuman, VerdictDeny, VerdictPlanOnly, VerdictUnknown:
		return true
	}
	return false
}

// isValidOpType 例外规则 op_types 合法域（oagentkit/toolgate#133）：OpType 是
// 封闭词表，拼错（toolcall / ToolCall / execute-step …）在运行期表现为
// slices.Contains 永假、规则对所有操作永失配——deny 规则因此变静默死字
// （fail-open，#86 点名的「deny 最坏失效形态」在 op_types 字段的复现），与
// verdict 拼错同款失效形态。加载期 fail-fast 同一纪律。
func isValidOpType(s string) bool {
	switch OpType(s) {
	case OpToolCall, OpExecuteStep, OpPlanSubmit:
		return true
	}
	return false
}

// verdictDisposition 裁决→执行处置的唯一映射单源（oagentkit/toolgate#53）：
// AuditGate 装饰器与 Stage 适配器都必须经它取放行/拒绝结论，谁也不许再自写
// 一份 if/switch——#40 的教训正是两条判定路径各判各的，一面修了/漏修了另一面
// 毫无感知，静默漂移到行为相反为止。新增 Verdict 值时只改这里（忘了登记会先
// 被本函数的 fail-closed 兜住，测试再当场红）。
//
// 一切非 auto 的拒绝均不可重试：deny 是策略否定，重试不会让策略变松；
// need_human/plan_only 的下一步是带外人工动作，把「需要人」翻译成「多试
// 几次」只会撞出退避风暴。认不出的裁决同样拒绝（fail-closed）——猜错的代价
// 不是少放行一次；known=false 供调用方把「未识别」如实写进审计理由。
func verdictDisposition(v Verdict) (allow, retryable, known bool) {
	switch v {
	case VerdictAuto:
		return true, false, true
	case VerdictNeedHuman, VerdictDeny, VerdictPlanOnly, VerdictUnknown:
		return false, false, true
	default:
		return false, false, false
	}
}
