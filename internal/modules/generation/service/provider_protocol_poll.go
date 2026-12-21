package service

import (
	"mfncanvas/internal/shared/protocol"
)

func ProtocolDetachedPolling(adapter protocol.Adapter, mode string) bool {
	// 影策同构：仅 video|image 可分离回查；audio 始终进程内轮询。
	return adapter != nil && adapter.Metadata().DetachedPolling && (mode == "video" || mode == "image")
}
