package application

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
)

// BenchmarkReadAgentToolPolicy 测量每次模型步骤/工具调用读取策略的 settings 查询开销。
func BenchmarkReadAgentToolPolicy(b *testing.B) {
	db := testdb.OpenTestDB(b)
	svc := New(db, Deps{})
	if _, err := svc.SaveAgentToolPolicy("admin-1", 1, []string{"get_node"}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.AgentToolPolicy(); err != nil {
			b.Fatal(err)
		}
	}
}
