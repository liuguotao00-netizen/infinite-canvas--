package auth

import (
	authsvc "mfncanvas/internal/modules/auth/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func RequestMeta(r *http.Request) authsvc.SessionMeta {
	return authsvc.SessionMetaFromRequest(
		httpx.ClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For")),
		r.UserAgent(),
		r.Header.Get("X-Device-Id"),
		r.Header.Get("X-Device-Name"),
	)
}
