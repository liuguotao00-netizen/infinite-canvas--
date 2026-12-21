package redis

import (
	"sync"
	"testing"

	goredis "github.com/redis/go-redis/v9"
)

func TestManagerCloseIsTerminalAndIsolated(t *testing.T) {
	first, second := NewManager(), NewManager()
	first.client = goredis.NewClient(&goredis.Options{})
	second.client = goredis.NewClient(&goredis.Options{})
	defer second.Close()
	other := second.client
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := first.Close(); err != nil {
				t.Error(err)
			}
			if c, err := first.Client(); c != nil || err == nil {
				t.Error("关闭后不能重新建立连接")
			}
			if c, err := second.Client(); c != other || err != nil {
				t.Error("另一实例的连接受到了影响")
			}
		}()
	}
	wg.Wait()
}
