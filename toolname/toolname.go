// Package toolname 工具名 → 程序内可用的标识符**名字**（IdentifierName）：一条**单一真相**。
//
// 生命周期: Stable（v0.33.0 定级）——只允许 additive 变更（新增导出符号 /
// 新增方法且给零值默认实现 / 新增错误值）；改签名、改语义、改默认值、
// 删导出符号都算 breaking。
//
// 本包 2027-01-02 自 oagentkit/toolname 并回 toolgate（toolgate#251），
// import 路径变为 github.com/oagentkit/toolgate/toolname。沿革：原在
// goagent-kernel 内，v0.58.0 上移 oekit/pkg，v0.59.0 自 oekit/pkg 归位到
// 独立仓 github.com/oagentkit/toolname（v0.1.0–v0.2.2 冻结）。kernel 侧的
// 兼容变更判定规则（docs/api-compat.md）与逐包定级表（api-lifecycle.yaml）
// 随包迁出后已不含本包——本包的 breaking 判定以上述口径为准。
//
// # 它为什么是一个独立包，而不是两处各写一份
//
// 工具名要在两处被规整成同一个字符串：
//
//   - 生产侧（goagent-kernel 的 tooldisclose）：从工具目录派生给模型看的
//     调用形态，形态里的函数名必须是**净化后**的名字——因为程序里真正挂上去的
//     就是净化后的那个（kernel 的 ptc 把绑定挂在 host.<净化名> 上）。
//   - 消费侧（goagent-kernel 的 ptc）：把绑定挂到 host 对象上，并校验形态串里的
//     函数名等于净化后的绑定名。
//
// 两侧必须**逐字一致**，否则就是「生产侧派得出、消费侧认不出」的夹缝：
// 生产侧返回 `get-logs(h)`，消费侧要的是 `get_logs(h)`，于是形态在装配期
// 被拒——而症状是「工具明明在目录里，程序就是调不通」，排查时极容易先
// 怀疑模型或宿主。
//
// 这条规则**曾经**在两个包里各写一份（规范名写成两份、净化规则又各写一份），
// 于是两侧对「工具名长什么样」的假设漂移开：生产侧照抄目录里的原名，
// 消费侧按净化后的名字挂载，契约在文档里写着「直接可用」，代码里却拒。
//
// 抄一份规则省一个包，但那份规则有边界（数字开头补前缀、前导非法字符跳过、
// 撞名即拒），任何一边改了而另一边没改，契约就静默断掉——而断掉的形态
// 是「文档说好的，程序就是跑不通」。
//
// # 规整规则
//
//	字母、数字、_ 、$        保留
//	数字出现在首位            前置 _（9lives → _9lives）
//	其他字符（- . 空格等）    已开始则记为 _；尚未开始则跳过（-x- → x_）
//	全部非法                  结果为空串（调用方必须处理，不能当合法名字用）
//
// 「前导非法字符跳过而不是记为 _」是刻意的：`-x-` 规整成 `x_` 而不是 `_x_`，
// 前者读起来像名字，后者像内部产物。
//
// # 判定与产出的是 IdentifierName，不是保留字安全的绑定标识符
//
// 本包判/产的是 ECMAScript 的 IdentifierName（合法标识符**名字**）：字母、
// 数字、_、$ 且首位非数字——**不排除保留字**（class / await / yield / delete /
// new / switch 等原样放行）。主消费面是属性名位置（kernel 的 ptc 把绑定挂在
// `host.<净化名>` 上，`host.class` 属性访问合法），该位置保留字合法，故
// IsJSIdent("class") 为 true、Normalize("class") 为 "class"。保留字按规范
// **不能作绑定标识符**（`var class = 1` 是 SyntaxError）；要把结果当绑定名、
// 解构名或裸名被调用者用的下游，必须自行避开保留字（如追加后缀）。
// 这是 v0.1.0 起的既有语义（本包 Stable：改语义算 breaking），文档按同一
// 口径写实（oagentkit/toolname#3）。
//
// # 撞名是调用方的事，本包不拦
//
// `get-logs` 与 `get_logs` 规整后同名。拦不拦、报什么错，取决于调用方
// 的语义（kernel 的 ptc 把它当装配期错误拒掉，因为顶替意味着副作用错位）。
// 本包只提供规则，不做集合级别的判定。
package toolname

// IsJSIdent 判定 s 是否为合法的 JS 标识符**名字**（IdentifierName：字母/数字/_/$，
// 首位不能是数字，可作属性名 `host.<名>`）。
//
// ⚠️ 不排除 ECMAScript 保留字：class / await / yield / static / implements /
// interface / package / let / enum / delete / switch / new / function / return /
// void / typeof 等原样返回 true——属性名位置保留字合法，但保留字**不能作绑定
// 标识符**（`var class = 1` / `class(h)` 均为 SyntaxError）。把结果当绑定名、
// 解构名或裸名被调用者用时，调用方须自行避开保留字（oagentkit/toolname#3）。
//
// 与 Normalize 的区别：IsJSIdent 只问「原样用行不行」，
// Normalize 问「不行的话该用哪个」。两者必须用同一套字符规则，
// 否则会出现「这里说行、那里规整成另一个」的夹缝。
func IsJSIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r == '$':
		case r >= '0' && r <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Normalize 把工具名规整成合法 JS 标识符**名字**（IdentifierName，可作属性名）。
//
// 返回空串表示这个名字**无法**规整（全部字符非法）——调用方必须把它当
// 「这个名字用不了」处理，不能当合法名字继续用：空名会让程序里的
// `host.<名字>` 根本不存在，症状是「调用了一个不存在的函数」，
// 远不如「这个名字非法」直观。
//
// 规整不保证唯一：`get-logs` 与 `get_logs` 都得到 `get_logs`。
// 是否允许由调用方决定（kernel 的 ptc 选择在装配期拒，因为顶替意味着副作用错位）。
//
// 保留字原样保留（Normalize("class") == "class"，与 IsJSIdent 同口径——属性名
// 位置合法）；若下游把净化名当绑定标识符用，须自行避开保留字（见包注释）。
func Normalize(name string) string {
	var b []rune
	started := false
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_' || r == '$':
			b = append(b, r)
			started = true
		case r >= '0' && r <= '9':
			if !started {
				b = append(b, '_')
			}
			b = append(b, r)
			started = true
		default:
			if started {
				b = append(b, '_')
			}
		}
	}
	return string(b)
}
