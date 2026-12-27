package canvas

import (
	"context"
	"errors"
	"io"
	"net/http"

	canvasmod "mfncanvas/internal/modules/canvas"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

const (
	canvasVideoFramesBodyLimit = 4096
	canvasVideoURLMaxBytes     = 8192
)

// StartCanvasVideoAnalysis 创建独立视频分析会话：仅接受单个 file 或 url 表单项，
// 请求体上限为 100 MB 视频 + 1 MiB multipart 开销，不创建任何模型任务。
func (endpoints Handler) StartCanvasVideoAnalysis(w http.ResponseWriter, r *http.Request) {
	user, ok := canvasVideoRequestUser(endpoints, w, r)
	if !ok {
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, user.ID, "video", canvasTaskRateLimit, "视频分析请求过于频繁") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, canvasmod.MaxCanvasAnalysisVideoBytes+(1<<20))
	form, err := r.MultipartReader()
	if err != nil {
		httpx.FailError(w, kernel.BadRequest("请提交一个视频文件或视频 URL"))
		return
	}

	part, err := form.NextPart()
	if err != nil {
		httpx.FailError(w, kernel.BadRequest("缺少视频文件或视频 URL"))
		return
	}

	var upload io.Reader
	var videoURL string
	switch part.FormName() {
	case "file":
		if part.FileName() == "" {
			httpx.FailError(w, kernel.BadRequest("请选择视频文件"))
			return
		}
		upload = part
	case "url":
		data, readErr := io.ReadAll(io.LimitReader(part, canvasVideoURLMaxBytes+1))
		if readErr != nil || len(data) == 0 || len(data) > canvasVideoURLMaxBytes {
			httpx.FailError(w, kernel.BadRequest("视频 URL 无效"))
			return
		}
		videoURL = string(data)
	default:
		httpx.FailError(w, kernel.BadRequest("视频来源字段无效"))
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
	result, err := endpoints.CanvasVideoUseCases.Start(r.Context(), user.ID, upload, videoURL, verifyEnd)
	if err != nil {
		failCanvasVideoAnalysis(w, err)
		return
	}
	httpx.OK(w, result)
}

// CanvasVideoAnalysisFrames 按毫秒区间与游标读取视频帧，游标/区间校验在 canvas 会话层完成。
func (endpoints Handler) CanvasVideoAnalysisFrames(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := canvasVideoRequestUser(endpoints, w, r)
	if !ok {
		return
	}
	if id == "" {
		httpx.FailError(w, kernel.BadRequest("视频分析 ID 无效"))
		return
	}
	var window canvasmod.CanvasVideoFrameWindow
	if err := httpx.DecodeJSONWithLimit(w, r, &window, canvasVideoFramesBodyLimit); err != nil {
		return
	}
	batch, err := endpoints.CanvasVideoUseCases.Frames(r.Context(), user.ID, id, window)
	if err != nil {
		failCanvasVideoAnalysis(w, err)
		return
	}
	httpx.OK(w, batch)
}

// CloseCanvasVideoAnalysis 主动结束会话并释放临时目录与配额；重复关闭幂等返回成功。
func (endpoints Handler) CloseCanvasVideoAnalysis(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := canvasVideoRequestUser(endpoints, w, r)
	if !ok {
		return
	}
	if id == "" {
		httpx.FailError(w, kernel.BadRequest("视频分析 ID 无效"))
		return
	}
	endpoints.CanvasVideoUseCases.Close(user.ID, id)
	httpx.OK(w, nil)
}

func canvasVideoRequestUser(endpoints Handler, w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok || user.ID == "" {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return AuthUser{}, false
	}
	return user, true
}

// failCanvasVideoAnalysis 把视频分析错误统一映射为 kernel.AppError 信封，禁止回显内部路径/FFmpeg 输出。
func failCanvasVideoAnalysis(w http.ResponseWriter, err error) {
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		httpx.FailError(w, appErr)
		return
	}
	var sizeErr *http.MaxBytesError
	switch {
	case errors.Is(err, canvasmod.ErrCanvasVideoSourceForm),
		errors.Is(err, canvasmod.ErrCanvasVideoInvalidSource),
		errors.Is(err, canvasmod.ErrCanvasVideoInvalidWindow):
		message := canvasmod.ErrCanvasVideoInvalidWindow.Error()
		if errors.Is(err, canvasmod.ErrCanvasVideoSourceForm) {
			message = canvasmod.ErrCanvasVideoSourceForm.Error()
		} else if errors.Is(err, canvasmod.ErrCanvasVideoInvalidSource) {
			message = canvasmod.ErrCanvasVideoInvalidSource.Error()
		}
		httpx.FailError(w, kernel.BadRequest(message))
	case errors.Is(err, canvasmod.ErrCanvasVideoSourceUnavailable):
		httpx.FailError(w, kernel.NewBusinessError(kernel.ReasonCanvasVideoSourceUnavailable, canvasmod.ErrCanvasVideoSourceUnavailable.Error()))
	case errors.Is(err, canvasmod.ErrCanvasVideoAnalysisNotFound):
		httpx.FailError(w, kernel.NotFound(canvasmod.ErrCanvasVideoAnalysisNotFound.Error()))
	case errors.Is(err, canvasmod.ErrCanvasVideoAnalysisBusy):
		w.Header().Set("Retry-After", "1")
		appErr := kernel.NewBusinessError(kernel.ReasonCanvasVideoAnalysisBusy, canvasmod.ErrCanvasVideoAnalysisBusy.Error())
		appErr.Retryable = true
		httpx.FailError(w, appErr)
	case errors.Is(err, canvasmod.ErrCanvasVideoTooLarge), errors.As(err, &sizeErr):
		httpx.FailError(w, kernel.NewBusinessError(kernel.ReasonCanvasVideoTooLarge, canvasmod.ErrCanvasVideoTooLarge.Error()))
	case errors.Is(err, canvasmod.ErrCanvasVideoNoDecoder):
		httpx.FailError(w, kernel.NewBusinessError(kernel.ReasonCanvasVideoNoDecoder, canvasmod.ErrCanvasVideoNoDecoder.Error()))
	case errors.Is(err, context.DeadlineExceeded):
		httpx.FailError(w, kernel.NewBusinessError(kernel.ReasonTimeout, "视频分析超时"))
	default:
		httpx.FailError(w, kernel.NewBusinessErrorWithCause(kernel.ReasonCanvasVideoExtractionFailed, "视频无法读取或取帧失败", err))
	}
}
