package handler

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/websocket"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

func newDeviceWSSUpgrader() *websocket.Upgrader {
	return &websocket.Upgrader{
		ReadBufferSize:  8192,
		WriteBufferSize: 8192,
		// 设备连接为无浏览器 Cookie 的机器到机器通信，握手前已强制拒绝任何携带 Cookie 的请求并完成 Ed25519 验签。
		CheckOrigin: func(r *http.Request) bool {
			return r != nil && len(r.Cookies()) == 0
		},
	}
}

// Connect GET /api/bridge/v1/connect：建立设备反向 WSS 控制通道。
// 强制拒绝携带浏览器 Cookie 的请求，校验 Bearer mfba_ + X-Bridge-Timestamp (±120s) + X-Bridge-Signature，
// 监听 sseShutdownCh 优雅关闭，并使用 observability.RecoverGoroutine 托管读泵协程。
func (e Endpoints) Connect(w http.ResponseWriter, r *http.Request) {
	if r == nil || len(r.Cookies()) > 0 {
		httpx.FailError(w, kernel.Unauthorized("设备反向通道拒绝携带浏览器 Cookie 的请求"))
		return
	}
	rawToken, ok := extractStrictBearerToken(r.Header.Get("Authorization"))
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("缺少有效的设备 Bearer 访问令牌"))
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	dev, err := app.VerifyConnectHandshakeWithNonce(
		r.Context(),
		rawToken,
		r.Header.Get("X-Bridge-Timestamp"),
		r.Header.Get("X-Bridge-Signature"),
		r.Header.Get("X-Bridge-Nonce"),
	)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	sess, err := app.OpenSession(r.Context(), dev)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	defer app.CloseSession(sess)

	conn, err := newDeviceWSSUpgrader().Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	readDone := make(chan struct{})
	defer func() {
		_ = conn.Close()
		<-readDone
	}()

	pongWait := bridgedto.OfflineAfter
	conn.SetReadLimit(bridgedto.MaxControlFrameBytes)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	writeEnvelope := func(env bridgedto.Envelope) error {
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(env)
	}

	logger := e.Logger
	if logger == nil {
		logger = slog.Default()
	}

	go func() {
		defer close(readDone)
		defer cancel()
		defer observability.RecoverGoroutine("bridge_wss_reader", nil)
		for {
			_, payload, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(pongWait))
			var env bridgedto.Envelope
			if json.Unmarshal(payload, &env) != nil {
				logger.Warn("bridge wss invalid json frame", "deviceId", sess.DeviceID)
				continue
			}
			if handleErr := app.HandleSessionMessage(ctx, sess, env); handleErr != nil {
				logger.Warn("bridge wss handle message failed",
					"deviceId", sess.DeviceID,
					"type", env.Type,
					"messageId", env.MessageID,
					"err", handleErr,
				)
			}
		}
	}()

	ticker := time.NewTicker(bridgedto.DefaultHeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-e.ShutdownCh:
			_ = conn.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down"),
				time.Now().Add(time.Second),
			)
			return
		case <-sess.Done:
			for {
				select {
				case pending := <-sess.Out:
					_ = writeEnvelope(pending)
				default:
					_ = conn.WriteControl(
						websocket.CloseMessage,
						websocket.FormatCloseMessage(websocket.CloseNormalClosure, "session replaced or revoked"),
						time.Now().Add(time.Second),
					)
					return
				}
			}
		case env := <-sess.Out:
			if writeEnvelope(env) != nil {
				return
			}
		case <-ticker.C:
			app.TouchSessionLease(ctx, sess)
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		}
	}
}

// UploadArtifactByToken PUT /api/bridge/v1/artifacts/:id/upload?token=...
func (e Endpoints) UploadArtifactByToken(w http.ResponseWriter, r *http.Request, id string) {
	if r == nil || len(r.Cookies()) > 0 {
		httpx.FailError(w, kernel.Unauthorized("设备产物上传接口拒绝携带浏览器 Cookie 的请求"))
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	limited := io.LimitReader(r.Body, bridgedto.MaxArtifactBytes+1)
	res, err := app.UploadArtifactByToken(
		r.Context(),
		id,
		r.URL.Query().Get("token"),
		limited,
		r.Header.Get("X-Artifact-SHA256"),
		r.Header.Get("Content-Type"),
	)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DownloadArtifactBySignedURL GET /api/bridge/v1/artifacts/:id/download?device=&exp=&sig=
func (e Endpoints) DownloadArtifactBySignedURL(w http.ResponseWriter, r *http.Request, id string) {
	if r == nil || len(r.Cookies()) > 0 {
		httpx.FailError(w, kernel.Unauthorized("设备产物下载接口拒绝携带浏览器 Cookie 的请求"))
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	q := r.URL.Query()
	meta, stream, err := app.OpenArtifactBySignedDownload(
		r.Context(),
		id,
		q.Get("device"),
		q.Get("exp"),
		q.Get("sig"),
	)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	defer stream.Close()
	writeAttachmentStream(w, meta.Filename, meta.MimeType, meta.SHA256, meta.SizeBytes, stream)
}

// DeviceWhoAmI GET /api/bridge/v1/whoami
func (e Endpoints) DeviceWhoAmI(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	res, err := app.DeviceWhoAmI(r.Context(), dev)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceWalletBalance GET /api/bridge/v1/wallet/balance
func (e Endpoints) DeviceWalletBalance(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	bal, err := app.DeviceWalletBalance(r.Context(), dev)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bal)
}

// DeviceUnpair POST /api/bridge/v1/unpair
func (e Endpoints) DeviceUnpair(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if err := app.RevokeDevice(r.Context(), dev.UserID, dev.ID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bridgedto.DeviceRevokeResponse{Revoked: true, DeviceID: dev.ID})
}

// DeviceListCanvases GET /api/bridge/v1[/mcp]/canvases
func (e Endpoints) DeviceListCanvases(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	limit, err := parseBoundedLimit(r, 20, 50)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	res, err := app.DeviceListCanvases(r.Context(), dev, page, limit, r.URL.Query().Get("search"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceCreateCanvas POST /api/bridge/v1[/mcp]/canvases
func (e Endpoints) DeviceCreateCanvas(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if e.RequireWritable != nil {
		if err := e.RequireWritable(dev.UserID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.CreateCanvasRequest
	if err := httpx.DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := app.DeviceCreateCanvas(r.Context(), dev, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceGetCanvas GET /api/bridge/v1[/mcp]/canvases/:id
func (e Endpoints) DeviceGetCanvas(w http.ResponseWriter, r *http.Request, id string) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	q := r.URL.Query()
	res, err := app.DeviceGetCanvas(r.Context(), dev, id, bridgedto.GetCanvasOptions{
		Mode:   q.Get("mode"),
		NodeID: q.Get("nodeId"),
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceApplyCanvasOps POST /api/bridge/v1[/mcp]/canvases/:id/ops
func (e Endpoints) DeviceApplyCanvasOps(w http.ResponseWriter, r *http.Request, id string) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if e.RequireWritable != nil {
		if err := e.RequireWritable(dev.UserID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.CanvasOpRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 512<<10); err != nil {
		return
	}
	res, err := app.DeviceApplyCanvasOps(r.Context(), dev, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceListAssets GET /api/bridge/v1[/mcp]/assets
func (e Endpoints) DeviceListAssets(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	limit, err := parseBoundedLimit(r, 20, 50)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	res, err := app.DeviceListAssets(r.Context(), dev, limit)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceGetTask GET /api/bridge/v1[/mcp]/tasks/:id
func (e Endpoints) DeviceGetTask(w http.ResponseWriter, r *http.Request, id string) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	res, err := app.DeviceGetTask(r.Context(), dev, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceListResources GET /api/bridge/v1/resources
func (e Endpoints) DeviceListResources(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	limit, err := parseBoundedLimit(r, 30, 100)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	res, err := app.DeviceListResources(r.Context(), dev, r.URL.Query().Get("kind"), limit)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceGetResource GET /api/bridge/v1/resources/:id
func (e Endpoints) DeviceGetResource(w http.ResponseWriter, r *http.Request, id string) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	res, err := app.DeviceGetResource(r.Context(), dev, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceDownloadResource GET /api/bridge/v1/resources/:id/download
func (e Endpoints) DeviceDownloadResource(w http.ResponseWriter, r *http.Request, id string) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	meta, stream, err := app.DeviceOpenResource(r.Context(), dev, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	defer stream.Close()
	writeAttachmentStream(w, meta.Filename, meta.MimeType, "", meta.SizeBytes, stream)
}

// DeviceUploadResource POST /api/bridge/v1/resources/upload
func (e Endpoints) DeviceUploadResource(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if e.RequireWritable != nil {
		if err := e.RequireWritable(dev.UserID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, bridgedto.MaxArtifactBytes+(1<<20))
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		httpx.FailError(w, kernel.BadRequest("无法解析上传表单或文件超出限制"))
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	var fileHeaders []*http.Request
	_ = fileHeaders
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		httpx.FailError(w, kernel.BadRequest("缺少上传字段 file"))
		return
	}
	res, err := app.DeviceUploadResource(r.Context(), dev, files[0])
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceListModels GET /api/bridge/v1/models
func (e Endpoints) DeviceListModels(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	q := r.URL.Query()
	res, err := app.DeviceListModels(r.Context(), dev, q.Get("capability"), q.Get("search"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceGetModelSchema GET /api/bridge/v1/models/:id/schema
func (e Endpoints) DeviceGetModelSchema(w http.ResponseWriter, r *http.Request, id string) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	res, err := app.DeviceGetModelSchema(r.Context(), dev, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceListTools GET /api/bridge/v1/tools
func (e Endpoints) DeviceListTools(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	gw, err := e.requireExternalGateway()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	res, err := gw.DeviceListExternalTools(r.Context(), dev)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// DeviceQueryTool POST /api/bridge/v1/tools/query
func (e Endpoints) DeviceQueryTool(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	gw, err := e.requireExternalGateway()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.ExternalToolQueryRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 1<<20); err != nil {
		return
	}
	out, err := gw.DeviceQueryExternalTool(r.Context(), dev, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, out)
}

// DeviceProposeTool POST /api/bridge/v1/tools/propose
func (e Endpoints) DeviceProposeTool(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if e.RequireWritable != nil {
		if err := e.RequireWritable(dev.UserID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	gw, err := e.requireExternalGateway()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.ExternalToolProposeRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 1<<20); err != nil {
		return
	}
	out, err := gw.DeviceProposeExternalTool(r.Context(), dev, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, out)
}

// DeviceWork GET/POST /api/bridge/v1/tools/work
func (e Endpoints) DeviceWork(w http.ResponseWriter, r *http.Request) {
	dev, _, err := e.requireDeviceFromRequest(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	gw, err := e.requireExternalGateway()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		out, err := gw.DeviceConversationWork(r.Context(), dev, bridgedto.ExternalWorkRequest{
			ProjectID:      q.Get("projectId"),
			CanvasID:       q.Get("canvasId"),
			ConversationID: q.Get("conversationId"),
		}, "read")
		if err != nil {
			httpx.FailError(w, err)
			return
		}
		httpx.OK(w, out)
		return
	}
	if e.RequireWritable != nil {
		if err := e.RequireWritable(dev.UserID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	var req bridgedto.ExternalWorkRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 128<<10); err != nil {
		return
	}
	out, err := gw.DeviceConversationWork(r.Context(), dev, req, "propose")
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, out)
}
