package canvas

import (
	"errors"
	"io"
	canvasmod "mfncanvas/internal/modules/canvas"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func (endpoints Handler) StartCanvasVideoAnalysis(w http.ResponseWriter, r *http.Request) {
	user, _ := endpoints.UserFromContext(r.Context())
	if !endpoints.enforceCanvasWriteRateLimit(w, r, user.ID, "video", canvasTaskRateLimit, "视频分析请求过于频繁") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, canvasmod.MaxCanvasAnalysisVideoBytes+(1<<20))
	form, err := r.MultipartReader()
	if err != nil {
		httpx.FailWithStatus(w, http.StatusBadRequest, "请提交一个视频文件或视频 URL")
		return
	}

	part, err := form.NextPart()
	if err != nil {
		httpx.FailWithStatus(w, http.StatusBadRequest, "缺少视频文件或视频 URL")
		return
	}

	var upload io.Reader
	var videoURL string
	switch part.FormName() {
	case "file":
		if part.FileName() == "" {
			httpx.FailWithStatus(w, http.StatusBadRequest, "请选择视频文件")
			return
		}
		upload = part
	case "url":
		data, err := io.ReadAll(io.LimitReader(part, 8193))
		if err != nil || len(data) == 0 || len(data) > 8192 {
			httpx.FailWithStatus(w, http.StatusBadRequest, "视频 URL 无效")
			return
		}
		videoURL = string(data)
	default:
		httpx.FailWithStatus(w, http.StatusBadRequest, "视频来源字段无效")
		return
	}

	verifyEnd := func() error {
		if _, err := form.NextPart(); !errors.Is(err, io.EOF) {
			return canvasmod.ErrCanvasVideoSourceForm
		}
		return nil
	}
	if upload == nil {
		if err := verifyEnd(); err != nil {
			failCanvasVideoAnalysis(w, err)
			return
		}
		verifyEnd = nil
	}
	result, err := endpoints.Videos.Start(r.Context(), user.ID, upload, videoURL, verifyEnd)
	if err != nil {
		failCanvasVideoAnalysis(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Handler) CanvasVideoAnalysisFrames(w http.ResponseWriter, r *http.Request, id string) {
	var window canvasmod.CanvasVideoFrameWindow
	if err := httpx.DecodeJSONWithLimit(w, r, &window, 4096); err != nil {
		return
	}
	user, _ := endpoints.UserFromContext(r.Context())
	batch, err := endpoints.Videos.Frames(r.Context(), user.ID, id, window)
	if err != nil {
		failCanvasVideoAnalysis(w, err)
		return
	}
	httpx.OK(w, batch)
}

func (endpoints Handler) CloseCanvasVideoAnalysis(w http.ResponseWriter, r *http.Request, id string) {
	user, _ := endpoints.UserFromContext(r.Context())
	endpoints.Videos.End(user.ID, id)
	httpx.OK(w, nil)
}

func failCanvasVideoAnalysis(w http.ResponseWriter, err error) {
	var sizeErr *http.MaxBytesError
	switch {
	case errors.Is(err, canvasmod.ErrCanvasVideoSourceForm):
		httpx.FailWithStatus(w, http.StatusBadRequest, canvasmod.ErrCanvasVideoSourceForm.Error())
	case errors.Is(err, canvasmod.ErrCanvasVideoSourceUnavailable):
		httpx.FailWithStatus(w, http.StatusFailedDependency, canvasmod.ErrCanvasVideoSourceUnavailable.Error())
	case errors.Is(err, canvasmod.ErrCanvasVideoAnalysisNotFound):
		httpx.FailWithStatus(w, http.StatusNotFound, canvasmod.ErrCanvasVideoAnalysisNotFound.Error())
	case errors.Is(err, canvasmod.ErrCanvasVideoAnalysisBusy):
		httpx.FailWithStatus(w, http.StatusTooManyRequests, canvasmod.ErrCanvasVideoAnalysisBusy.Error())
	case errors.Is(err, canvasmod.ErrCanvasVideoTooLarge), errors.As(err, &sizeErr):
		httpx.FailWithStatus(w, http.StatusRequestEntityTooLarge, canvasmod.ErrCanvasVideoTooLarge.Error())
	case errors.Is(err, canvasmod.ErrCanvasVideoNoDecoder):
		httpx.FailWithStatus(w, http.StatusUnprocessableEntity, canvasmod.ErrCanvasVideoNoDecoder.Error())
	default:
		httpx.FailWithStatus(w, http.StatusUnprocessableEntity, "视频无法读取或取帧失败")
	}
}
