package service

import (
	"context"
	"errors"
	"time"
)

type declarativePollPolicy struct {
	InitialDelay time.Duration
	Interval     time.Duration
	MaxDuration  time.Duration
	Sleep        func(context.Context, time.Duration) error
}

type declarativePollOutcome struct {
	Done   bool
	Result map[string]interface{}
	Delay  time.Duration
}

func defaultDeclarativePollPolicy(mode string, intervalSeconds int) declarativePollPolicy {
	interval := 2500 * time.Millisecond
	if mode == "video" {
		interval = 30 * time.Second
		if intervalSeconds > 0 {
			interval = time.Duration(intervalSeconds) * time.Second
		}
	}
	return declarativePollPolicy{
		InitialDelay: interval,
		Interval:     interval,
		MaxDuration:  30 * time.Minute,
		Sleep:        sleepContext,
	}
}

func runDeclarativePollLoop(ctx context.Context, policy declarativePollPolicy, query func(context.Context) (declarativePollOutcome, error)) (map[string]interface{}, error) {
	if policy.Sleep == nil {
		policy.Sleep = sleepContext
	}
	if policy.Interval <= 0 {
		policy.Interval = 2500 * time.Millisecond
	}
	if policy.MaxDuration <= 0 {
		policy.MaxDuration = 30 * time.Minute
	}
	deadline := time.Now().Add(policy.MaxDuration)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	nextDelay := policy.InitialDelay
	for time.Now().Before(deadline) {
		if nextDelay > 0 {
			if err := policy.Sleep(ctx, nextDelay); err != nil {
				return nil, err
			}
		}
		outcome, err := query(ctx)
		if err != nil {
			return nil, err
		}
		if outcome.Done {
			return outcome.Result, nil
		}
		nextDelay = outcome.IntervalFallback(policy.Interval)
	}
	return nil, errors.New("声明式协议轮询超时")
}

func (o declarativePollOutcome) IntervalFallback(fallback time.Duration) time.Duration {
	if o.Delay > 0 {
		return o.Delay
	}
	return fallback
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
