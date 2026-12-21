package payment

import "testing"

func TestRemovalIsolation(t *testing.T) {
	a := NewLifecycle(func(string, string) (int64, error) { return 1, nil })
	b := NewLifecycle(func(string, string) (int64, error) { return 0, nil })
	if a.CheckRemoval("p") == nil || b.CheckRemoval("p") != nil {
		t.Fatal("订单检查实例串用")
	}
}
