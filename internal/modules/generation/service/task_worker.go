package service

import "time"

// DefaultDetachedProviderPollDelay 是上游进入后台异步生成后的默认回查间隔；
// 需要覆盖时通过 generation application Deps 注入实例配置，不再使用包级可变变量。
const DefaultDetachedProviderPollDelay = 15 * time.Second
