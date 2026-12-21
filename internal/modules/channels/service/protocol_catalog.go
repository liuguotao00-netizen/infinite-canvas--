package service

import (
	"errors"
)

var ErrProtocolRegistryUnavailable = errors.New("协议运行时未初始化")
