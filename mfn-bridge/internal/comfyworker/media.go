package comfyworker

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/textproto"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxReferenceBytes          int64 = 64 << 20
	maxTotalResultDataURLBytes int64 = 96 << 20
)

type outputItem struct {
	Filename  string
	Subfolder string
	Type      string
	Kind      string
}

var (
	errReferenceTooLarge = errors.New("参考素材超过 64MB")
	errEmptyReference    = errors.New("参考素材为空")
)

var sharedPublicMediaClient = newPublicMediaClient()

func publicMediaClient() *http.Client {
	return sharedPublicMediaClient
}

func uploadReferences(ctx context.Context, comfy string, payload jsonMap) (map[string]string, error) {
	files := map[string]string{}
	for _, group := range []any{payload["referenceImages"], payload["referenceVideos"], payload["referenceAudios"], payload["mask"]} {
		values := sliceValue(group)
		if len(values) == 0 && group != nil {
			values = []any{group}
		}
		for _, raw := range values {
			media, ok := mapValue(raw)
			if !ok {
				continue
			}
			if filename := stringValue(media["filename"]); filename != "" {
				files[stringValue(media["id"])] = filename
				continue
			}
			reader, mimeType, closer, err := openMediaStream(ctx, media)
			if err != nil {
				return nil, err
			}
			if reader == nil {
				continue
			}
			name := safeName(firstNonEmpty(stringValue(media["id"]), randomID())) + extensionForMime(mimeType)
			uploadedName, uploadErr := uploadComfyMediaStream(ctx, comfy, name, mimeType, reader, maxReferenceBytes)
			if closer != nil {
				_ = closer.Close()
			}
			if errors.Is(uploadErr, errEmptyReference) {
				continue
			}
			if uploadErr != nil {
				return nil, uploadErr
			}
			if id := stringValue(media["id"]); id != "" {
				files[id] = uploadedName
			}
		}
	}
	return files, nil
}

func estimateBase64DecodedLen(encoded string) int64 {
	rawLen := len(encoded)
	if rawLen == 0 {
		return 0
	}
	padding := 0
	if encoded[rawLen-1] == '=' {
		padding++
	}
	if rawLen >= 2 && encoded[rawLen-2] == '=' {
		padding++
	}
	decoded := base64.StdEncoding.DecodedLen(rawLen) - padding
	if decoded < 0 {
		return 0
	}
	return int64(decoded)
}

func openMediaStream(ctx context.Context, media jsonMap) (io.Reader, string, io.Closer, error) {
	dataURL := stringValue(media["dataUrl"])
	mimeType := firstNonEmpty(stringValue(media["mimeType"]), stringValue(media["type"]))
	if strings.HasPrefix(dataURL, "data:") {
		comma := strings.IndexByte(dataURL, ',')
		if comma < 0 {
			return nil, "", nil, errors.New("参考素材 data URL 格式无效")
		}
		header := dataURL[5:comma]
		if mimeType == "" {
			mimeType = strings.Split(header, ";")[0]
		}
		encoded := strings.TrimSpace(dataURL[comma+1:])
		if estimateBase64DecodedLen(encoded) > maxReferenceBytes {
			return nil, "", nil, errReferenceTooLarge
		}
		decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded))
		return decoder, firstNonEmpty(mimeType, "application/octet-stream"), nil, nil
	}
	remoteURL := stringValue(media["url"])
	if remoteURL == "" {
		return nil, "", nil, nil
	}
	if err := assertPublicRemoteURL(remoteURL); err != nil {
		return nil, "", nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, remoteURL, nil)
	if err != nil {
		return nil, "", nil, fmt.Errorf("构造远程参考素材请求失败：%w", err)
	}
	response, err := publicMediaClient().Do(request)
	if err != nil {
		return nil, "", nil, fmt.Errorf("下载远程参考素材失败：%w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		_ = response.Body.Close()
		return nil, "", nil, fmt.Errorf("下载远程参考素材失败 HTTP %d", response.StatusCode)
	}
	if response.ContentLength > maxReferenceBytes {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		_ = response.Body.Close()
		return nil, "", nil, errors.New("远程参考素材超过 64MB")
	}
	if mimeType == "" {
		mimeType = strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0])
	}
	return response.Body, firstNonEmpty(mimeType, "application/octet-stream"), response.Body, nil
}

func uploadComfyMediaStream(
	ctx context.Context,
	comfy, name, mimeType string,
	content io.Reader,
	maxBytes int64,
) (string, error) {
	if maxBytes <= 0 {
		maxBytes = maxReferenceBytes
	}
	first := make([]byte, 1)
	n, firstErr := content.Read(first)
	if n == 0 {
		if errors.Is(firstErr, io.EOF) {
			return "", errEmptyReference
		}
		if firstErr != nil {
			return "", fmt.Errorf("读取参考素材失败：%w", firstErr)
		}
		return "", errEmptyReference
	}
	var combined io.Reader = bytes.NewReader(first[:n])
	if !errors.Is(firstErr, io.EOF) {
		combined = io.MultiReader(combined, content)
	}

	pipeReader, pipeWriter := io.Pipe()
	writer := multipart.NewWriter(pipeWriter)
	contentType := writer.FormDataContentType()

	writeErrCh := make(chan error, 1)
	go func() {
		var writeErr error
		defer func() {
			if writeErr != nil {
				_ = pipeWriter.CloseWithError(writeErr)
			} else {
				_ = pipeWriter.Close()
			}
			writeErrCh <- writeErr
		}()
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "image", "filename": name}))
		header.Set("Content-Type", firstNonEmpty(mimeType, "application/octet-stream"))
		part, err := writer.CreatePart(header)
		if err != nil {
			writeErr = err
			return
		}
		limited := io.LimitReader(combined, maxBytes+1)
		written, err := io.Copy(part, limited)
		if err != nil {
			writeErr = err
			return
		}
		if written > maxBytes {
			writeErr = errReferenceTooLarge
			return
		}
		if err := writer.Close(); err != nil {
			writeErr = err
			return
		}
	}()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(comfy, "/")+"/upload/image", pipeReader)
	if err != nil {
		_ = pipeReader.CloseWithError(err)
		<-writeErrCh
		return "", err
	}
	request.Header.Set("Content-Type", contentType)

	response, doErr := comfyHTTP.Do(request)
	if doErr != nil {
		_ = pipeReader.CloseWithError(doErr)
	}
	writeErr := <-writeErrCh
	if writeErr != nil {
		if response != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
			_ = response.Body.Close()
		}
		return "", writeErr
	}
	if doErr != nil {
		return "", doErr
	}
	defer response.Body.Close()
	dataResponse, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("ComfyUI 上传参考素材失败 HTTP %d: %.500s", response.StatusCode, dataResponse)
	}
	var payload jsonMap
	if json.Unmarshal(dataResponse, &payload) != nil {
		return "", errors.New("ComfyUI 上传响应不是有效 JSON")
	}
	uploadedName := stringValue(payload["name"])
	if uploadedName == "" {
		return "", errors.New("ComfyUI 上传响应缺少文件名")
	}
	return uploadedName, nil
}

func assertPublicRemoteURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return errors.New("远程参考素材只允许无凭证的 HTTP/HTTPS 公网地址")
	}
	hostname := strings.ToLower(strings.Trim(parsed.Hostname(), "[]"))
	if hostname == "localhost" || strings.HasSuffix(hostname, ".localhost") || strings.HasSuffix(hostname, ".local") {
		return errors.New("拒绝访问本机或私网远程参考素材地址")
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(context.Background(), hostname)
	if err != nil || len(addresses) == 0 {
		return errors.New("远程参考素材域名无法解析")
	}
	for _, address := range addresses {
		if isPrivateIP(address.IP) {
			return errors.New("拒绝访问解析到本机或私网的远程参考素材地址")
		}
	}
	return nil
}

func newPublicMediaClient() *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(addresses) == 0 {
				return nil, errors.New("远程参考素材域名无法解析")
			}
			for _, candidate := range addresses {
				if isPrivateIP(candidate.IP) {
					return nil, errors.New("拒绝访问解析到本机或私网的远程参考素材地址")
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(addresses[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   2 * time.Minute,
		Transport: transport,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("远程参考素材重定向次数过多")
			}
			return assertPublicRemoteURL(request.URL.String())
		},
	}
}

var blockedRemoteIPPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("fec0::/10"),
}

func isPrivateIP(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	address = address.Unmap()
	for _, prefix := range blockedRemoteIPPrefixes {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// collectResult 从 ComfyUI /view 拉取所有输出产物并编码为 DataURL，
// 严格输出主后端 decodeWorkflowResultMediaURLs 唯一认可的权威结构：
// {"media": [{"type": "image|video|audio", "dataUrl": "data:<mime>;base64,...", "mimeType": "<mime>"}]}。
func collectResult(ctx context.Context, comfy string, history jsonMap) (jsonMap, error) {
	outputs := make([]outputItem, 0)
	root, _ := mapValue(history["outputs"])
	for _, nodeID := range sortedNodeIDs(root) {
		collectOutputItems(root[nodeID], "", &outputs)
	}
	if len(outputs) == 0 {
		return nil, errors.New("ComfyUI 没有返回可下载产物")
	}

	media := make([]any, 0, len(outputs))
	var totalDataURLBytes int64
	baseURL := strings.TrimRight(strings.TrimSpace(comfy), "/")

	for _, item := range outputs {
		if item.Kind != "image" && item.Kind != "video" && item.Kind != "audio" {
			continue
		}
		remaining := maxTotalResultDataURLBytes - totalDataURLBytes
		if remaining <= 0 {
			return nil, errors.New("artifact_size_exceeded: 产物编码后合计超过 96MiB 安全上限")
		}
		// Base64 编码后长度为原始字节数的 4/3，因此单文件原始字节上限不超过 remaining * 3 / 4。
		maxRawBytes := (remaining * 3) / 4
		if maxRawBytes <= 0 {
			return nil, errors.New("artifact_size_exceeded: 产物编码后合计超过 96MiB 安全上限")
		}
		rawBytes, contentType, err := downloadComfyOutput(ctx, baseURL, item, maxRawBytes)
		if err != nil {
			return nil, err
		}
		mimeType := strings.TrimSpace(strings.Split(contentType, ";")[0])
		if mimeType == "" || mimeType == "application/octet-stream" {
			mimeType = mimeForName(item.Filename)
		}
		dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(rawBytes)
		totalDataURLBytes += int64(len(dataURL))
		if totalDataURLBytes > maxTotalResultDataURLBytes {
			return nil, errors.New("artifact_size_exceeded: 产物编码后合计超过 96MiB 安全上限")
		}
		media = append(media, jsonMap{
			"type":     item.Kind,
			"dataUrl":  dataURL,
			"mimeType": mimeType,
		})
	}
	if len(media) == 0 {
		return nil, errors.New("ComfyUI 没有返回可用媒体产物")
	}
	return jsonMap{"media": media}, nil
}

func downloadComfyOutput(ctx context.Context, comfyBase string, item outputItem, maxBytes int64) ([]byte, string, error) {
	query := url.Values{
		"filename":  {item.Filename},
		"subfolder": {item.Subfolder},
		"type":      {firstNonEmpty(item.Type, "output")},
	}
	targetURL := comfyBase + "/view?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("构造 ComfyUI 产物下载请求失败：%w", err)
	}
	resp, err := comfyHTTP.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("下载 ComfyUI 产物失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("下载 ComfyUI 产物失败 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, "", errors.New("artifact_size_exceeded: 产物编码后合计超过 96MiB 安全上限")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("读取 ComfyUI 产物字节失败：%w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, "", errors.New("artifact_size_exceeded: 产物编码后合计超过 96MiB 安全上限")
	}
	if len(data) == 0 {
		return nil, "", fmt.Errorf("ComfyUI 产物 %q 为空", item.Filename)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func collectOutputItems(value any, forcedKind string, output *[]outputItem) {
	if items := sliceValue(value); len(items) > 0 {
		for _, child := range items {
			collectOutputItems(child, forcedKind, output)
		}
		return
	}
	item, ok := mapValue(value)
	if !ok {
		return
	}
	if filename := stringValue(item["filename"]); filename != "" {
		kind := forcedKind
		if kind == "" {
			kind = outputKind(filename)
		}
		if kind != "other" {
			*output = append(*output, outputItem{Filename: filename, Subfolder: stringValue(item["subfolder"]), Type: firstNonEmpty(stringValue(item["type"]), "output"), Kind: kind})
		}
		return
	}
	for key, child := range item {
		kind := ""
		switch key {
		case "videos":
			kind = "video"
		case "audio", "audios":
			kind = "audio"
		case "images", "gifs", "files":
			kind = forcedKind
		}
		collectOutputItems(child, kind, output)
	}
}

func safeName(value string) string {
	var result strings.Builder
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') || (character >= '0' && character <= '9') || character == '_' || character == '-' {
			result.WriteRune(character)
		}
		if result.Len() >= 64 {
			break
		}
	}
	if result.Len() == 0 {
		return "reference"
	}
	return result.String()
}

func extensionForMime(value string) string {
	mediaType, _, _ := mime.ParseMediaType(value)
	switch strings.ToLower(mediaType) {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	case "image/avif":
		return ".avif"
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "video/quicktime":
		return ".mov"
	case "video/x-matroska":
		return ".mkv"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	case "audio/ogg":
		return ".ogg"
	case "audio/mp4", "audio/x-m4a":
		return ".m4a"
	case "audio/flac":
		return ".flac"
	case "audio/aac":
		return ".aac"
	default:
		return ".bin"
	}
}

func mimeForName(value string) string {
	extension := strings.ToLower(filepath.Ext(value))
	switch extension {
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mkv":
		return "video/x-matroska"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".mp3":
		return "audio/mpeg"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".png":
		return "image/png"
	case ".bmp":
		return "image/bmp"
	case ".avif":
		return "image/avif"
	default:
		return "application/octet-stream"
	}
}

func outputKind(value string) string {
	extension := strings.ToLower(filepath.Ext(value))
	if stringIn(extension, ".mp4", ".webm", ".mov", ".m4v", ".mkv") {
		return "video"
	}
	if stringIn(extension, ".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac") {
		return "audio"
	}
	if stringIn(extension, ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".avif") {
		return "image"
	}
	return "other"
}
