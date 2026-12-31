package handler

import (
	"net/http"
	"strconv"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	"mfncanvas/internal/platform/httpx"
)

// LatestRelease GET /api/bridge/releases/latest：已登录用户读取客户端安装包清单。
func (e Endpoints) LatestRelease(w http.ResponseWriter, r *http.Request) {
	if _, err := e.requireWebUser(r.Context()); err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	manifest, err := app.LatestRelease(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, manifest)
}

// PreviewDeviceAuthorization GET /api/bridge/device-authorizations/preview?token=...
func (e Endpoints) PreviewDeviceAuthorization(w http.ResponseWriter, r *http.Request) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	res, err := app.PreviewPairing(r.Context(), user.ID, r.URL.Query().Get("token"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// ApproveDeviceAuthorization POST /api/bridge/device-authorizations/approve
func (e Endpoints) ApproveDeviceAuthorization(w http.ResponseWriter, r *http.Request) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if e.RequireWritable != nil {
		if err := e.RequireWritable(user.ID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.PairingDecisionRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 16<<10); err != nil {
		return
	}
	res, err := app.DecidePairing(r.Context(), user.ID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// ListDevices GET /api/bridge/devices
func (e Endpoints) ListDevices(w http.ResponseWriter, r *http.Request) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	devices, err := app.ListDevices(r.Context(), user.ID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bridgedto.DeviceListResponse{Devices: devices})
}

// GetDevice GET /api/bridge/devices/:id
func (e Endpoints) GetDevice(w http.ResponseWriter, r *http.Request, id string) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	dev, err := app.GetDevice(r.Context(), user.ID, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, dev)
}

// UpdateDevice PATCH /api/bridge/devices/:id
func (e Endpoints) UpdateDevice(w http.ResponseWriter, r *http.Request, id string) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if e.RequireWritable != nil {
		if err := e.RequireWritable(user.ID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.DeviceUpdateRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 16<<10); err != nil {
		return
	}
	dev, err := app.UpdateDeviceProfile(r.Context(), user.ID, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, dev)
}

// RevokeDevice DELETE /api/bridge/devices/:id
func (e Endpoints) RevokeDevice(w http.ResponseWriter, r *http.Request, id string) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if err := app.RevokeDevice(r.Context(), user.ID, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bridgedto.DeviceRevokeResponse{Revoked: true, DeviceID: id})
}

// ListJobs GET /api/bridge/jobs
func (e Endpoints) ListJobs(w http.ResponseWriter, r *http.Request) {
	user, err := e.requireWebUser(r.Context())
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
	jobs, err := app.ListJobs(r.Context(), user.ID, r.URL.Query().Get("deviceId"), limit)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bridgedto.JobListResponse{Jobs: jobs})
}

// CreateJob POST /api/bridge/jobs
func (e Endpoints) CreateJob(w http.ResponseWriter, r *http.Request) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if e.RequireWritable != nil {
		if err := e.RequireWritable(user.ID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.JobCreateRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 64<<10); err != nil {
		return
	}
	req.PublicOrigin = requestPublicOrigin(r)
	job, err := app.CreateJob(r.Context(), user.ID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, job)
}

// GetJob GET /api/bridge/jobs/:id（支持 ?waitSec=1..45 长轮询，监听 sseShutdownCh 优雅返回）。
func (e Endpoints) GetJob(w http.ResponseWriter, r *http.Request, id string) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	waitSec, _ := strconv.Atoi(r.URL.Query().Get("waitSec"))
	var job bridgedto.JobView
	if waitSec > 0 {
		job, err = app.WaitJob(r.Context(), user.ID, id, waitSec)
	} else {
		job, err = app.GetJob(r.Context(), user.ID, id)
	}
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, job)
}

// ListJobEvents GET /api/bridge/jobs/:id/events
func (e Endpoints) ListJobEvents(w http.ResponseWriter, r *http.Request, id string) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if after < 0 {
		after = 0
	}
	events, err := app.JobEvents(r.Context(), user.ID, id, after)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bridgedto.JobEventListResponse{Events: events})
}

// CancelJob POST /api/bridge/jobs/:id/cancel
func (e Endpoints) CancelJob(w http.ResponseWriter, r *http.Request, id string) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.JobCancelRequest
	if err := httpx.DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	job, err := app.CancelJob(r.Context(), user.ID, id, req.Reason)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, job)
}

// ReconcileJob POST /api/bridge/jobs/:id/reconcile
func (e Endpoints) ReconcileJob(w http.ResponseWriter, r *http.Request, id string) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.JobReconcileRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 16<<10); err != nil {
		return
	}
	job, err := app.ReconcileJob(r.Context(), user.ID, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, job)
}

// DownloadArtifactForUser GET /api/bridge/artifacts/:id/download
func (e Endpoints) DownloadArtifactForUser(w http.ResponseWriter, r *http.Request, id string) {
	user, err := e.requireWebUser(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	meta, stream, err := app.OpenArtifactForUser(r.Context(), user.ID, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	defer stream.Close()
	writeAttachmentStream(w, meta.Filename, meta.MimeType, meta.SHA256, meta.SizeBytes, stream)
}
