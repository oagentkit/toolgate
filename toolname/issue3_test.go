package toolname

import "testing"

// TestReservedWordsAreIdentifierNamesNotBindings #3 回归：本包判/产的是
// IdentifierName（标识符名字，可作属性名 host.<名>），不排除 ECMAScript 保留字
// ——16 个保留字全部原样放行，与包注释/README 的契约一致。Stable 纪律下改语义
// 算 breaking，本单按文档收口（issue 给出的兼容修法）；若未来语义收紧，须同步
// 改此表与文档。
func TestReservedWordsAreIdentifierNamesNotBindings(t *testing.T) {
	reserved := []string{
		"class", "await", "yield", "static", "implements", "interface",
		"package", "let", "enum", "delete", "switch", "new", "function",
		"return", "void", "typeof",
	}
	for _, w := range reserved {
		if !IsJSIdent(w) {
			t.Errorf("IsJSIdent(%q) = false, want true（IdentifierName 口径：属性名位置保留字合法）", w)
		}
		if got := Normalize(w); got != w {
			t.Errorf("Normalize(%q) = %q, want %q（与 IsJSIdent 同口径，保留字原样保留）", w, got, w)
		}
	}
	// 对照：非标识符名字形态仍按字符规则拒绝/规整。
	if IsJSIdent("class-name") || Normalize("class-name") != "class_name" {
		t.Fatal("对照失真：含非法字符的形态仍应被拒绝/规整")
	}
}
