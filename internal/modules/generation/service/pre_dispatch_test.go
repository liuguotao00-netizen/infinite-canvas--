package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

func TestEvaluateGenerationModerationLocalAndRemote(t *testing.T) {
	// 1. 本地敏感词拦截
	policy := generationdto.GenerationModerationPolicy{
		Enabled:         true,
		BlockedKeywords: []string{"ForbiddenWord", "涉政敏感词"},
	}
	err := EvaluateGenerationModeration(context.Background(), nil, policy, []string{"请画一张 forbiddenword 海报"}, nil)
	appErr, ok := err.(*kernel.AppError)
	if !ok || appErr.Status != http.StatusBadRequest || appErr.Reason != ReasonContentPolicyViolation {
		t.Fatalf("expected 400 content_policy_violation, got %v", err)
	}
	if err := EvaluateGenerationModeration(context.Background(), nil, policy, []string{"正常商业产品主图"}, nil); err != nil {
		t.Fatalf("benign prompt should pass: %v", err)
	}

	// 2. 远程 Moderation API 按类别过滤拦截
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-mod" {
			t.Errorf("missing bearer auth header: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"flagged":true,"categories":{"violence":true,"sexual":false}}]}`))
	}))
	defer srv.Close()

	remotePolicy := generationdto.GenerationModerationPolicy{
		Enabled:           true,
		RemoteEnabled:     true,
		RemoteEndpointURL: srv.URL,
		RemoteAPIKey:      "sk-mod",
		BlockedCategories: []string{"sexual"},
		TimeoutSeconds:    3,
	}
	// 只拦 sexual 时 violence 放行
	if err := EvaluateGenerationModeration(context.Background(), srv.Client(), remotePolicy, []string{"action scene"}, nil); err != nil {
		t.Fatalf("unlisted category should pass when BlockedCategories is set: %v", err)
	}
	// 放进 violence 时拦截
	remotePolicy.BlockedCategories = []string{"violence"}
	if err := EvaluateGenerationModeration(context.Background(), srv.Client(), remotePolicy, []string{"action scene"}, nil); err == nil {
		t.Fatal("listed category violence must be blocked")
	}
}

func TestRemoteModerationCircuitBreakerTripsAfterThreeFailures(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream down"))
	}))
	defer srv.Close()

	metrics := observability.NewMetrics()
	holder := NewGenerationPolicyHolder(nil)
	holder.SetCompiled(CompileGenerationPolicy(generationdto.GenerationPolicySetting{
		Moderation: generationdto.GenerationModerationPolicy{
			Enabled:           true,
			RemoteEnabled:     true,
			RemoteEndpointURL: srv.URL,
			TimeoutSeconds:    2,
			FailOpen:          false,
		},
	}, ""))

	// 连续 3 次 502 均真实访问上游并触发熔断。
	for i := 0; i < 3; i++ {
		err := holder.EvaluateModeration(context.Background(), srv.Client(), []string{"hello"}, nil, metrics)
		if err == nil {
			t.Fatalf("attempt %d: expected fail-closed error", i+1)
		}
	}
	if hits.Load() != 3 {
		t.Fatalf("expected 3 upstream hits before circuit open, got %d", hits.Load())
	}

	// 第 4 次处于 15s 熔断冷却期：绝不再发上游请求，立即按 FailOpen 裁决。
	if err := holder.EvaluateModeration(context.Background(), srv.Client(), []string{"hello"}, nil, metrics); err == nil {
		t.Fatal("circuit open with FailOpen=false must reject immediately")
	}
	if hits.Load() != 3 {
		t.Fatalf("circuit open must short-circuit without calling upstream, hits=%d", hits.Load())
	}

	holder.SetCompiled(CompileGenerationPolicy(generationdto.GenerationPolicySetting{
		Moderation: generationdto.GenerationModerationPolicy{
			Enabled:           true,
			RemoteEnabled:     true,
			RemoteEndpointURL: srv.URL,
			TimeoutSeconds:    2,
			FailOpen:          true,
		},
	}, ""))
	if err := holder.EvaluateModeration(context.Background(), srv.Client(), []string{"hello"}, nil, metrics); err != nil {
		t.Fatalf("circuit open with FailOpen=true must pass immediately, got %v", err)
	}
	if hits.Load() != 3 {
		t.Fatalf("circuit open with FailOpen=true must not call upstream, hits=%d", hits.Load())
	}

	// 手动重置实例级熔断器后恢复正常探测。
	holder.ResetModerationBreaker()
	if err := holder.EvaluateModeration(context.Background(), srv.Client(), []string{"hello"}, nil, metrics); err != nil {
		t.Fatalf("after reset with FailOpen=true should pass: %v", err)
	}
	if hits.Load() != 4 {
		t.Fatalf("expected upstream hit after breaker reset, got %d", hits.Load())
	}
}

func TestPrepareGenerationPolicyValidatesEndpointEvenWhenRemoteDisabled(t *testing.T) {
	input := DefaultGenerationPolicy()
	input.Moderation.RemoteEnabled = false
	input.Moderation.RemoteEndpointURL = "http://127.0.0.1:8080/internal-admin"
	_, _, err := PrepareGenerationPolicyForSave(nil, input, "admin-1", time.Now().UTC())
	if err == nil {
		t.Fatal("expected SSRF validation error even when RemoteEnabled=false")
	}
}

func buildJPEGWithExifOrientation(t *testing.T, img image.Image, orientation uint16, bigEndian bool) []byte {
	t.Helper()
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	data := raw.Bytes()
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		t.Fatal("invalid jpeg")
	}
	var bo binary.ByteOrder = binary.LittleEndian
	byteOrderTag := []byte{'I', 'I'}
	if bigEndian {
		bo = binary.BigEndian
		byteOrderTag = []byte{'M', 'M'}
	}
	// 构造最小合法 TIFF + IFD0（1 条 Tag 0x0112 Orientation）
	tiff := make([]byte, 8+2+12+4)
	copy(tiff[0:2], byteOrderTag)
	bo.PutUint16(tiff[2:4], 0x002A)
	bo.PutUint32(tiff[4:8], 8) // IFD0 offset
	bo.PutUint16(tiff[8:10], 1)
	bo.PutUint16(tiff[10:12], 0x0112)      // Tag Orientation
	bo.PutUint16(tiff[12:14], 3)           // Type SHORT
	bo.PutUint32(tiff[14:18], 1)           // Count 1
	bo.PutUint16(tiff[18:20], orientation) // Value
	bo.PutUint32(tiff[22:26], 0)           // Next IFD offset

	payload := append([]byte("Exif\x00\x00"), tiff...)
	segLen := uint16(len(payload) + 2)
	var out bytes.Buffer
	out.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, segLen)
	out.Write(payload)
	out.Write(data[2:])
	return out.Bytes()
}

func TestReadAndApplyJPEGExifOrientationBothEndianness(t *testing.T) {
	// 40x20 图像，左上角画红色，其余蓝色，旋转 90°(Orientation=6)后宽高应变为 20x40 且红点落在右上角。
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 255, A: 255})
		}
	}
	img.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})

	for _, tc := range []struct {
		name      string
		bigEndian bool
		orient    uint16
		wantW     int
		wantH     int
	}{
		{"little-endian-rot90", false, 6, 20, 40},
		{"big-endian-rot270", true, 8, 20, 40},
		{"big-endian-rot180", true, 3, 40, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := buildJPEGWithExifOrientation(t, img, tc.orient, tc.bigEndian)
			gotOrient := ReadJPEGExifOrientation(raw)
			if gotOrient != int(tc.orient) {
				t.Fatalf("ReadJPEGExifOrientation = %d, want %d", gotOrient, tc.orient)
			}
			// 即使体积远小于 MinTriggerKB，只要 orientation > 1 也必须强制扶正输出。
			policy := generationdto.GenerationImageCompressPolicy{
				Enabled:       true,
				MinTriggerKB:  4096,
				MaxLongSidePx: 2048,
				JPEGQuality:   85,
			}
			res := CompressReferenceImage(context.Background(), raw, "image/jpeg", policy, 0)
			if !res.Changed {
				t.Fatal("expected EXIF rotated JPEG to be normalized with Changed=true")
			}
			if res.Width != tc.wantW || res.Height != tc.wantH {
				t.Fatalf("normalized dims = %dx%d, want %dx%d", res.Width, res.Height, tc.wantW, tc.wantH)
			}
			if ReadJPEGExifOrientation(res.Data) != 1 {
				t.Fatalf("normalized JPEG must strip orientation tag, got %d", ReadJPEGExifOrientation(res.Data))
			}
		})
	}
}

func TestCompressReferenceImageSkipsAnimatedGIFAndFlattensOversizedAlpha(t *testing.T) {
	// 1. 多帧动态 GIF 必须跳过，不被截断为静图。
	pal := color.Palette{color.Black, color.White}
	f1 := image.NewPaletted(image.Rect(0, 0, 128, 128), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 128, 128), pal)
	var animBuf bytes.Buffer
	if err := gif.EncodeAll(&animBuf, &gif.GIF{
		Image: []*image.Paletted{f1, f2},
		Delay: []int{10, 10},
	}); err != nil {
		t.Fatal(err)
	}
	resGIF := CompressReferenceImage(context.Background(), animBuf.Bytes(), "image/gif", generationdto.GenerationImageCompressPolicy{
		Enabled:       true,
		MinTriggerKB:  1,
		MaxLongSidePx: 64,
		JPEGQuality:   85,
	}, 100)
	if resGIF.Changed || !bytes.Equal(resGIF.Data, animBuf.Bytes()) {
		t.Fatal("animated GIF must be skipped unchanged")
	}

	// 2. 高熵透明 PNG 当模型上限极严（PNG 缩至 512px 仍超限）时自动铺白底降级为 JPEG。
	var seed uint32 = 0x98765432
	nextByte := func() uint8 {
		seed = seed*1664525 + 1013904223
		return uint8(seed >> 24)
	}
	alphaImg := image.NewNRGBA(image.Rect(0, 0, 900, 900))
	for y := 0; y < 900; y++ {
		for x := 0; x < 900; x++ {
			a := uint8(255)
			if x < 100 {
				a = 0
			}
			alphaImg.SetNRGBA(x, y, color.NRGBA{R: nextByte(), G: nextByte(), B: nextByte(), A: a})
		}
	}
	var rawAlpha bytes.Buffer
	if err := png.Encode(&rawAlpha, alphaImg); err != nil {
		t.Fatal(err)
	}
	// 512x512 随机噪声 PNG > 400KB，而 JPEG 铺白底可压至 < 150KB。
	resFlatten := CompressReferenceImage(context.Background(), rawAlpha.Bytes(), "image/png", generationdto.GenerationImageCompressPolicy{
		Enabled:       true,
		MinTriggerKB:  64,
		MaxLongSidePx: 1024,
		JPEGQuality:   85,
	}, 180*1024)
	if !resFlatten.Changed || resFlatten.MimeType != "image/jpeg" || len(resFlatten.Data) > 180*1024 {
		t.Fatalf("oversized alpha PNG must flatten to white JPEG within limit: changed=%v mime=%q bytes=%d", resFlatten.Changed, resFlatten.MimeType, len(resFlatten.Data))
	}
}

func TestCompressReferenceImageOpaqueAlphaAndLogarithmicProbe(t *testing.T) {
	// 构造 2400x1600 不透明高熵 PNG（模拟真实照片体积 > 1MB）
	opaqueImg := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	var seed uint32 = 0x12345678
	nextByte := func() uint8 {
		seed = seed*1664525 + 1013904223
		return uint8(seed >> 24)
	}
	for y := 0; y < 1600; y++ {
		for x := 0; x < 2400; x++ {
			opaqueImg.SetRGBA(x, y, color.RGBA{R: nextByte(), G: nextByte(), B: nextByte(), A: 255})
		}
	}
	var rawOpaque bytes.Buffer
	if err := png.Encode(&rawOpaque, opaqueImg); err != nil {
		t.Fatal(err)
	}

	policy := generationdto.GenerationImageCompressPolicy{
		Enabled:       true,
		MinTriggerKB:  64,
		MaxLongSidePx: 1024,
		JPEGQuality:   85,
	}
	res := CompressReferenceImage(context.Background(), rawOpaque.Bytes(), "image/png", policy, 0)
	if !res.Changed || res.MimeType != "image/jpeg" || len(res.Data) >= rawOpaque.Len() {
		t.Fatalf("opaque oversized PNG should compress to smaller JPEG: changed=%v mime=%q before=%d after=%d", res.Changed, res.MimeType, rawOpaque.Len(), len(res.Data))
	}
	if res.Width != 1024 || res.Height != 682 {
		t.Fatalf("unexpected compressed dimensions: %dx%d", res.Width, res.Height)
	}

	// 验证对数探针压缩能够把高熵图收敛到严格的 modelMaxBytes 以内。
	strictRes := CompressReferenceImage(context.Background(), rawOpaque.Bytes(), "image/png", policy, 180*1024)
	if !strictRes.Changed || strictRes.MimeType != "image/jpeg" || len(strictRes.Data) > 180*1024 {
		t.Fatalf("strict modelMaxBytes compression failed: changed=%v mime=%q bytes=%d", strictRes.Changed, strictRes.MimeType, len(strictRes.Data))
	}

	// 构造带透明通道的 1600x1200 高熵 PNG，无严格模型上限时必须保留 PNG 格式且体积缩小。
	alphaImg := image.NewNRGBA(image.Rect(0, 0, 1600, 1200))
	for y := 0; y < 1200; y++ {
		for x := 0; x < 1600; x++ {
			alpha := uint8(255)
			if x < 400 {
				alpha = 0
			}
			alphaImg.SetNRGBA(x, y, color.NRGBA{R: nextByte(), G: nextByte(), B: nextByte(), A: alpha})
		}
	}
	var rawAlpha bytes.Buffer
	if err := png.Encode(&rawAlpha, alphaImg); err != nil {
		t.Fatal(err)
	}
	resAlpha := CompressReferenceImage(context.Background(), rawAlpha.Bytes(), "image/png", policy, 0)
	if !resAlpha.Changed || resAlpha.MimeType != "image/png" || len(resAlpha.Data) >= rawAlpha.Len() {
		t.Fatalf("transparent PNG must stay PNG and shrink: changed=%v mime=%q before=%d after=%d", resAlpha.Changed, resAlpha.MimeType, rawAlpha.Len(), len(resAlpha.Data))
	}

	// 损坏数据安全回退原字节。
	bad := []byte("not-a-valid-image-payload-that-is-ignored")
	resBad := CompressReferenceImage(context.Background(), bad, "image/png", policy, 10)
	if resBad.Changed || resBad.MimeType != "image/png" || !bytes.Equal(resBad.Data, bad) {
		t.Fatal("invalid image bytes must gracefully fall back to original bytes")
	}
}
