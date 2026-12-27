package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	channelsservice "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
)

// tempFileBody 持有流式拼接好的受控临时请求体文件，提供精确字节数与幂等清理，
// 禁止用 io.NopCloser 包装 *os.File；同时在读至 io.EOF 或显式 Close 时自动关闭并删除临时文件。
type tempFileBody struct {
	file      *os.File
	path      string
	size      int64
	closeOnce sync.Once
}

func (b *tempFileBody) Read(p []byte) (int, error) {
	if b == nil || b.file == nil {
		return 0, io.EOF
	}
	n, err := b.file.Read(p)
	if errors.Is(err, io.EOF) {
		b.cleanup()
	}
	return n, err
}

func (b *tempFileBody) Close() error {
	b.cleanup()
	return nil
}

func (b *tempFileBody) cleanup() {
	if b == nil {
		return
	}
	b.closeOnce.Do(func() {
		if b.file != nil {
			_ = b.file.Close()
		}
		if strings.TrimSpace(b.path) != "" {
			_ = os.Remove(b.path)
		}
	})
}

type preparedProtocolBody struct {
	reader        io.Reader
	contentLength int64
	contentType   string
	cleanup       func()
}

func (svc Service) prepareProtocolRequestBody(ctx context.Context, cfg generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec) (preparedProtocolBody, error) {
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(spec.ContentType, ";")[0]))
	if spec.Body == nil && len(spec.Files) == 0 {
		return preparedProtocolBody{contentLength: 0, cleanup: func() {}}, nil
	}
	if len(spec.Files) > 0 && contentType != "multipart/form-data" {
		return preparedProtocolBody{}, fmt.Errorf("protocol file parts require multipart/form-data")
	}
	switch contentType {
	case "", "application/json":
		data, err := json.Marshal(spec.Body)
		if err != nil {
			return preparedProtocolBody{}, err
		}
		return preparedProtocolBody{
			reader:        bytes.NewReader(data),
			contentLength: int64(len(data)),
			contentType:   "application/json",
			cleanup:       func() {},
		}, nil
	case "application/x-www-form-urlencoded":
		values := url.Values{}
		for key, value := range generationsvc.ProtocolBodyObject(spec.Body) {
			for _, item := range generationsvc.ProtocolFormValues(value) {
				values.Add(key, item)
			}
		}
		encoded := values.Encode()
		return preparedProtocolBody{
			reader:        strings.NewReader(encoded),
			contentLength: int64(len(encoded)),
			contentType:   contentType,
			cleanup:       func() {},
		}, nil
	case "multipart/form-data":
		return svc.prepareStreamingMultipartBody(ctx, cfg, spec)
	case "application/octet-stream":
		switch value := spec.Body.(type) {
		case []byte:
			return preparedProtocolBody{
				reader:        bytes.NewReader(value),
				contentLength: int64(len(value)),
				contentType:   contentType,
				cleanup:       func() {},
			}, nil
		case string:
			if strings.HasPrefix(value, "data:") {
				mimeType, data, err := generationsvc.DecodeProtocolDataURL(value)
				if err != nil {
					return preparedProtocolBody{}, err
				}
				if strings.TrimSpace(mimeType) == "" {
					mimeType = contentType
				}
				return preparedProtocolBody{
					reader:        bytes.NewReader(data),
					contentLength: int64(len(data)),
					contentType:   mimeType,
					cleanup:       func() {},
				}, nil
			}
			return preparedProtocolBody{
				reader:        strings.NewReader(value),
				contentLength: int64(len(value)),
				contentType:   contentType,
				cleanup:       func() {},
			}, nil
		default:
			return preparedProtocolBody{}, fmt.Errorf("二进制协议请求体必须是字节或字符串")
		}
	default:
		return preparedProtocolBody{}, fmt.Errorf("声明式协议暂不支持 %s 请求体", spec.ContentType)
	}
}

// prepareStreamingMultipartBody 将声明式协议的 multipart 文件段流式写入受控临时文件，
// 避免多段大视频/音频参考素材在 bytes.Buffer 中产生 2x~3x 堆峰值，同时保留精确 Content-Length。
func (svc Service) prepareStreamingMultipartBody(ctx context.Context, cfg generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec) (preparedProtocolBody, error) {
	file, path, err := storagesvc.CreateMediaStreamTempFile("protocol-multipart")
	if err != nil {
		return preparedProtocolBody{}, err
	}
	cleanupOnErr := func() {
		_ = file.Close()
		_ = os.Remove(path)
	}
	writer := multipart.NewWriter(file)
	fields := generationsvc.ProtocolBodyObject(spec.Body)
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		for _, item := range generationsvc.ProtocolFormValues(fields[key]) {
			if err := writer.WriteField(key, item); err != nil {
				_ = writer.Close()
				cleanupOnErr()
				return preparedProtocolBody{}, err
			}
		}
	}
	for _, partSpec := range spec.Files {
		mediaFile, detectedMIME, err := svc.protocolMediaToTempFile(ctx, cfg, partSpec.Reference, generationsvc.MaxProtocolResponseBytes)
		if err != nil {
			_ = writer.Close()
			cleanupOnErr()
			return preparedProtocolBody{}, fmt.Errorf("读取 multipart 文件 %s 失败：%w", partSpec.Name, err)
		}
		filename := generationsvc.SafeProtocolFilename(partSpec.Filename)
		mimeType := strings.TrimSpace(partSpec.MIMEType)
		if mimeType == "" {
			mimeType = detectedMIME
		}
		if strings.TrimSpace(mimeType) == "" {
			mimeType = "application/octet-stream"
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, partSpec.Name, filename))
		header.Set("Content-Type", mimeType)
		part, err := writer.CreatePart(header)
		if err != nil {
			mediaFile.CloseAndRemove()
			_ = writer.Close()
			cleanupOnErr()
			return preparedProtocolBody{}, err
		}
		_, copyErr := io.Copy(part, mediaFile.File)
		mediaFile.CloseAndRemove()
		if copyErr != nil {
			_ = writer.Close()
			cleanupOnErr()
			return preparedProtocolBody{}, copyErr
		}
	}
	if err := writer.Close(); err != nil {
		cleanupOnErr()
		return preparedProtocolBody{}, err
	}
	info, err := file.Stat()
	if err != nil {
		cleanupOnErr()
		return preparedProtocolBody{}, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		cleanupOnErr()
		return preparedProtocolBody{}, err
	}
	body := &tempFileBody{file: file, path: path, size: info.Size()}
	return preparedProtocolBody{
		reader:        body,
		contentLength: info.Size(),
		contentType:   writer.FormDataContentType(),
		cleanup:       body.cleanup,
	}, nil
}

// protocolMediaToTempFile 流式解码 data URL 或流式下载参考素材到受控临时文件，消除整包 []byte 加载。
func (svc Service) protocolMediaToTempFile(ctx context.Context, cfg generationsvc.ProtocolTransportConfig, reference protocol.MediaReference, maxBytes int64) (*storagesvc.MediaStreamFile, string, error) {
	if dataURL := strings.TrimSpace(reference.DataURL); dataURL != "" {
		return streamDataURLToTempFile(dataURL, reference.MIMEType, maxBytes, "protocol-ref")
	}
	raw := strings.TrimSpace(reference.URL)
	if strings.HasPrefix(raw, "data:") {
		return streamDataURLToTempFile(raw, reference.MIMEType, maxBytes, "protocol-ref")
	}
	if raw == "" {
		return nil, "", errors.New("声明式协议媒体地址为空")
	}
	resolved, err := generationsvc.ResolveProtocolMediaURL(cfg.BaseURL, raw)
	if err != nil {
		return nil, "", err
	}
	if _, err := outbound.ValidateOutboundURL(resolved); err != nil {
		return nil, "", err
	}
	startedAt := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolved, nil)
	if err != nil {
		return nil, "", err
	}
	if generationsvc.SameProtocolOrigin(cfg.BaseURL, resolved) {
		outbound.ApplyOutboundHeaders(req, cfg.Headers)
		pcfg := channelsservice.ProtocolChannelConfig{APIKey: cfg.APIKey, SecretKey: cfg.SecretKey}
		if err := ApplyProtocolAuth(req, pcfg, protocol.ManifestAuth{}); err != nil {
			return nil, "", err
		}
	}
	resp, err := svc.httpClient(10 * time.Minute).Do(req)
	if err != nil {
		svc.emitDownloadLog(ctx, resolved, startedAt, 0, nil, err)
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("下载参考素材失败 HTTP %d", resp.StatusCode)
		svc.emitDownloadLog(ctx, resolved, startedAt, resp.StatusCode, nil, statusErr)
		return nil, "", statusErr
	}
	streamFile, err := storagesvc.StreamToTempFile(resp.Body, maxBytes, "protocol-ref")
	if err != nil {
		if errors.Is(err, storagesvc.ErrMediaStreamLimitExceeded) {
			limitErr := fmt.Errorf("参考素材超过 %d MB 限制", maxBytes>>20)
			svc.emitDownloadLog(ctx, resolved, startedAt, resp.StatusCode, nil, limitErr)
			return nil, "", limitErr
		}
		svc.emitDownloadLog(ctx, resolved, startedAt, resp.StatusCode, nil, err)
		return nil, "", err
	}
	mimeType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" {
		mimeType = strings.TrimSpace(reference.MIMEType)
	}
	if mimeType == "" {
		mimeType = strings.TrimSpace(strings.Split(http.DetectContentType(streamFile.Head), ";")[0])
	}
	svc.emitDownloadLog(ctx, resolved, startedAt, resp.StatusCode, nil, nil)
	return streamFile, mimeType, nil
}

func streamDataURLToTempFile(raw, fallbackMIME string, maxBytes int64, prefix string) (*storagesvc.MediaStreamFile, string, error) {
	comma := strings.IndexByte(raw, ',')
	if comma < 0 {
		return nil, "", errors.New("媒体 data URL 格式无效")
	}
	meta := raw[len("data:"):comma]
	mimeType := strings.TrimSpace(strings.Split(meta, ";")[0])
	if mimeType == "" {
		mimeType = strings.TrimSpace(fallbackMIME)
	}
	payload := strings.TrimSpace(raw[comma+1:])
	var src io.Reader
	if strings.Contains(strings.ToLower(meta), ";base64") {
		src = base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload))
	} else {
		decoded, err := url.QueryUnescape(payload)
		if err != nil {
			return nil, "", err
		}
		src = strings.NewReader(decoded)
	}
	streamFile, err := storagesvc.StreamToTempFile(src, maxBytes, prefix)
	if err != nil {
		if errors.Is(err, storagesvc.ErrMediaStreamLimitExceeded) {
			return nil, "", fmt.Errorf("媒体内容超过 %d MB 限制", maxBytes>>20)
		}
		return nil, "", err
	}
	if mimeType == "" {
		mimeType = strings.TrimSpace(strings.Split(http.DetectContentType(streamFile.Head), ";")[0])
	}
	return streamFile, mimeType, nil
}

type protocolResultDownload struct {
	jsonBody []byte
	file     *storagesvc.MediaStreamFile
	mimeType string
}

// executeProtocolResultStream 流式下载声明式协议独立结果端点：
//   - JSON 清单响应受 MaxProtocolResponseBytes 限制读入 jsonBody 供 adapter.ParsePoll 解析；
//   - 视频/图片/音频等二进制响应通过 StreamToTempFile 受控落盘（上限 maxBytes），彻底消除整包读取与 base64 3.3x 堆膨胀。
func (svc Service) executeProtocolResultStream(store *gorm.DB, ctx context.Context, cfg generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec, maxBytes int64) (*protocolResultDownload, error) {
	startedAt := time.Now()
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	requestURL := ""
	emit := func(statusCode int, responseBody []byte, err error) {
		svc.emitProtocolCallLog(ctx, spec, method, requestURL, startedAt, statusCode, responseBody, err)
	}
	if err := spec.Validate(); err != nil {
		emit(0, nil, err)
		return nil, err
	}
	prepared, err := svc.prepareProtocolRequestBody(ctx, cfg, spec)
	if err != nil {
		emit(0, nil, err)
		return nil, err
	}
	defer prepared.cleanup()
	requestURL, err = generationsvc.ProtocolRequestURL(cfg.BaseURL, spec)
	if err != nil {
		emit(0, nil, err)
		return nil, err
	}
	if _, err := outbound.ValidateOutboundURL(requestURL); err != nil {
		emit(0, nil, err)
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, requestURL, prepared.reader)
	if err != nil {
		emit(0, nil, err)
		return nil, err
	}
	if prepared.contentLength > 0 {
		req.ContentLength = prepared.contentLength
	}
	if prepared.contentType != "" {
		req.Header.Set("Content-Type", prepared.contentType)
	}
	for name, value := range spec.Headers {
		req.Header.Set(name, value)
	}
	outbound.ApplyOutboundHeaders(req, cfg.Headers)
	pcfg := channelsservice.ProtocolChannelConfig{APIKey: cfg.APIKey, SecretKey: cfg.SecretKey}
	if err := ApplyProtocolAuth(req, pcfg, spec.Auth); err != nil {
		emit(0, nil, err)
		return nil, err
	}
	if store != nil && generationsvc.ProviderRequestKindFromContext(ctx) == requestKindCreate {
		if err := svc.ensureProviderDispatchSending(store, ctx); err != nil {
			emit(0, nil, err)
			return nil, err
		}
	}
	resp, err := svc.httpClient(10 * time.Minute).Do(req)
	if err != nil {
		emit(0, nil, err)
		return nil, err
	}
	defer resp.Body.Close()

	ct := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, readErr := generationsvc.ReadLimitedProtocolBody(resp.Body)
		if readErr != nil {
			emit(resp.StatusCode, data, readErr)
			return nil, readErr
		}
		statusErr := generationsvc.ProtocolHTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       string(data),
			RetryAfter: generationsvc.ParseProtocolRetryAfter(resp.Header.Get("Retry-After")),
		}
		emit(resp.StatusCode, data, statusErr)
		return nil, statusErr
	}
	if ct == "application/json" || strings.HasSuffix(ct, "+json") {
		data, readErr := generationsvc.ReadLimitedProtocolBody(resp.Body)
		if readErr != nil {
			emit(resp.StatusCode, data, readErr)
			return nil, readErr
		}
		emit(resp.StatusCode, data, nil)
		return &protocolResultDownload{jsonBody: data, mimeType: ct}, nil
	}
	streamFile, streamErr := storagesvc.StreamToTempFile(resp.Body, maxBytes, "protocol-result")
	if streamErr != nil {
		if errors.Is(streamErr, storagesvc.ErrMediaStreamLimitExceeded) {
			limitErr := fmt.Errorf("下载媒体超过单文件 %dMB 限制", maxBytes>>20)
			emit(resp.StatusCode, nil, limitErr)
			return nil, limitErr
		}
		emit(resp.StatusCode, nil, streamErr)
		return nil, streamErr
	}
	if ct == "" {
		ct = strings.TrimSpace(strings.Split(http.DetectContentType(streamFile.Head), ";")[0])
	}
	emit(resp.StatusCode, nil, nil)
	return &protocolResultDownload{file: streamFile, mimeType: ct}, nil
}
