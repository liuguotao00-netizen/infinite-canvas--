package handler

import (
	"net/http"

	"mfncanvas/internal/service"
)

func requestMeta(r *http.Request) service.SessionMeta {
	return service.SessionMetaFromRequest(
		service.ClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For")),
		r.UserAgent(),
		r.Header.Get("X-Device-Id"),
		r.Header.Get("X-Device-Name"),
	)
}
