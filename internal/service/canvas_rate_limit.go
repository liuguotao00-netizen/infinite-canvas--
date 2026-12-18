package service

import (
	"sync"
	"time"
)

type rateWindow struct {
	count int
	reset time.Time
}

var (
	canvasRateMu sync.Mutex
	canvasRates  = map[string]rateWindow{}
)

func AllowCanvasRate(key string, limit int, window time.Duration) bool {
	now := time.Now()
	canvasRateMu.Lock()
	defer canvasRateMu.Unlock()
	current := canvasRates[key]
	if now.After(current.reset) {
		current = rateWindow{reset: now.Add(window)}
	}
	if current.count >= limit {
		canvasRates[key] = current
		return false
	}
	current.count++
	canvasRates[key] = current
	return true
}
