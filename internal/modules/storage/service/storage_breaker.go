package service

import (
	"errors"
)

var ErrStorageCircuitOpen = errors.New("对象存储连续写入失败，已暂停直传")
