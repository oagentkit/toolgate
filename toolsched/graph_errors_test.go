package toolsched

import (
	"errors"
	"strings"
	"testing"
)

// TestGraphErrorsCarrySentinels 调用图校验的四种坏形态各挂一个哨兵
// （oagentkit/toolgate#177）：宿主可程序化分流（重试模型 / 修装配 /
// 拒绝任务），不必解析中文文案。
//
// 文案口径：既有中文消息逐字保留在**前缀**里（按文案匹配的存量调用方零感知），
// 哨兵分类缀在其后。
func TestGraphErrorsCarrySentinels(t *testing.T) {
	s := &Scheduler{}
	cases := []struct {
		name     string
		calls    []Call
		sentinel error
		prefix   string // 既有消息文案（须逐字保留在前缀里）
	}{
		{"缺 ID", []Call{{ID: ""}}, ErrMissingID, "toolsched: 调用[0] 缺 ID"},
		{"ID 重复", []Call{{ID: "a"}, {ID: "a"}}, ErrDupID, "toolsched: 调用 ID 重复 \"a\""},
		{"依赖不存在", []Call{{ID: "a", DependsOn: []string{"ghost"}}}, ErrDanglingDep, "toolsched: 调用 \"a\" 依赖不存在的 \"ghost\""},
		{"依赖成环", []Call{
			{ID: "a", DependsOn: []string{"b"}},
			{ID: "b", DependsOn: []string{"a"}},
		}, ErrDepCycle, "toolsched: 依赖环（未排入: "},
	}
	for _, c := range cases {
		_, err := s.Schedule(c.calls)
		if err == nil {
			t.Fatalf("%s: 应报错", c.name)
		}
		if !errors.Is(err, c.sentinel) {
			t.Fatalf("%s: 哨兵不匹配（errors.Is 失败）: %v", c.name, err)
		}
		if !strings.HasPrefix(err.Error(), c.prefix) {
			t.Fatalf("%s: 既有中文文案应逐字保留在前缀: got %q want %q", c.name, err.Error(), c.prefix)
		}
		// 分支隔离：其余哨兵都不该命中（分流才分得清）
		for _, other := range cases {
			if other.sentinel == c.sentinel {
				continue
			}
			if errors.Is(err, other.sentinel) {
				t.Fatalf("%s: 不应命中其他哨兵 %v: %v", c.name, other.sentinel, err)
			}
		}
	}
}
