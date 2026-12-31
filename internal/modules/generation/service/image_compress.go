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
	"math"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	generationdto "mfncanvas/internal/modules/generation/dto"
)

const (
	compressMaxSourceSidePx     = 16384
	compressMaxSourcePixels     = 64_000_000 // 防像素炸弹 OOM
	compressDefaultQuality      = 85
	compressMinJPEGQuality      = 45
	compressMinFallbackSide     = 512
	compressLogStepDecay        = 0.97 // JPEG 质量每下降 1 档的经验体积衰减因子
	imageDecodeConcurrencyLimit = 4    // 高并发大图解码有界信号量槽数，防 64MP 并发 OOM
)

// CompressedImageResult 表示参考图片自动压缩或 EXIF 扶正后的内存结果。
type CompressedImageResult struct {
	Data     []byte
	MimeType string
	Width    int
	Height   int
	Changed  bool
}

// acquireImageDecodeSlot 申请实例级 4 槽有界大图解码槽位；上下文取消时立即返回错误避免堆积。
func acquireImageDecodeSlot(ctx context.Context, slots chan struct{}) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if slots == nil {
		return func() {}, nil
	}
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// ReadJPEGExifOrientation 零外部依赖解析 JPEG APP1 (0xFFE1) Exif\x00\x00 TIFF IFD0 中的 Orientation 标签 (0x0112)。
// 支持大端 (MM) 与小端 (II) 字节序；非 JPEG、无 EXIF 或数据截断时安全返回 1（正常方向）。
func ReadJPEGExifOrientation(raw []byte) int {
	if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xD8 {
		return 1
	}
	offset := 2
	for offset < len(raw) {
		// 跳过任意数量填充 0xFF 字节，定位真实标记字节。
		if raw[offset] != 0xFF {
			return 1
		}
		for offset < len(raw) && raw[offset] == 0xFF {
			offset++
		}
		if offset >= len(raw) {
			return 1
		}
		marker := raw[offset]
		offset++
		// SOS (0xDA) 或 EOI (0xD9) 后进入熵编码图像数据或结束，停止扫描。
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		// 无长度载荷的独立标记（RST0..RST7、TEM）。
		if (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			continue
		}
		if offset+2 > len(raw) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(raw[offset : offset+2]))
		if segLen < 2 || offset+segLen > len(raw) {
			return 1
		}
		payload := raw[offset+2 : offset+segLen]
		if marker == 0xE1 && len(payload) >= 14 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
			if orientation := parseTIFFExifOrientation(payload[6:]); orientation >= 1 && orientation <= 8 {
				return orientation
			}
		}
		offset += segLen
	}
	return 1
}

// parseTIFFExifOrientation 解析 TIFF 头与 IFD0 中 Tag 0x0112 (Orientation)。
func parseTIFFExifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I':
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M':
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 0x002A {
		return 1
	}
	ifd0Offset := int(bo.Uint32(tiff[4:8]))
	if ifd0Offset < 8 || ifd0Offset+2 > len(tiff) {
		return 1
	}
	entryCount := int(bo.Uint16(tiff[ifd0Offset : ifd0Offset+2]))
	entryBase := ifd0Offset + 2
	for i := 0; i < entryCount; i++ {
		pos := entryBase + i*12
		if pos+12 > len(tiff) {
			return 1
		}
		tag := bo.Uint16(tiff[pos : pos+2])
		if tag != 0x0112 {
			continue
		}
		fieldType := bo.Uint16(tiff[pos+2 : pos+4])
		count := bo.Uint32(tiff[pos+4 : pos+8])
		// Orientation 标准类型为 SHORT (3) 且 count >= 1，值直接内联在偏移 8..10 字节。
		if fieldType == 3 && count >= 1 {
			val := int(bo.Uint16(tiff[pos+8 : pos+10]))
			if val >= 1 && val <= 8 {
				return val
			}
		}
		return 1
	}
	return 1
}

// ApplyExifOrientation 按 EXIF Orientation (1..8) 对像素矩阵执行无损旋转/翻转扶正。
func ApplyExifOrientation(src image.Image, orientation int) image.Image {
	if src == nil || orientation <= 1 || orientation > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	dstW, dstH := w, h
	if orientation >= 5 && orientation <= 8 {
		dstW, dstH = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for sy := 0; sy < h; sy++ {
		for sx := 0; sx < w; sx++ {
			var dx, dy int
			switch orientation {
			case 2: // 水平镜像
				dx, dy = w-1-sx, sy
			case 3: // 旋转 180°
				dx, dy = w-1-sx, h-1-sy
			case 4: // 垂直镜像
				dx, dy = sx, h-1-sy
			case 5: // 主对角线转置
				dx, dy = sy, sx
			case 6: // 顺时针旋转 90°
				dx, dy = h-1-sy, sx
			case 7: // 反对角线转置
				dx, dy = h-1-sy, w-1-sx
			case 8: // 逆时针旋转 90°（顺时针 270°）
				dx, dy = sy, w-1-sx
			default:
				dx, dy = sx, sy
			}
			dst.Set(dx, dy, src.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return dst
}

// CompressReferenceImage 在发往上游前对超阈值、超模型体积上限或含 EXIF 旋转标记的参考图片执行纯内存扶正与收敛压缩：
//   - 仅返回发往上游的临时字节流，绝不篡改用户画布和对象存储中的原图资源；
//   - 自动解析并扶正 JPEG EXIF Orientation (2..8)，即便体积小于 MinTriggerKB 也强制扶正输出；
//   - 通过 4 槽有界信号量限制并发大图解码内存峰值；自动跳过多帧动态 GIF；
//   - 透明图优先以 png.DefaultCompression 保留透明通道，若缩至最小边仍超 modelMaxBytes 则自动铺白底转 JPEG；
//   - 不透明图/JPEG 采用首探 + 0.97^steps 对数公式解析定位目标质量，极速收敛至模型上限。
func CompressReferenceImage(
	ctx context.Context,
	raw []byte,
	mimeType string,
	policy generationdto.GenerationImageCompressPolicy,
	modelMaxBytes int64,
) CompressedImageResult {
	return compressReferenceImageWithSlots(ctx, nil, raw, mimeType, policy, modelMaxBytes)
}

func compressReferenceImageWithSlots(
	ctx context.Context,
	decodeSlots chan struct{},
	raw []byte,
	mimeType string,
	policy generationdto.GenerationImageCompressPolicy,
	modelMaxBytes int64,
) CompressedImageResult {
	unchanged := CompressedImageResult{Data: raw, MimeType: mimeType, Changed: false}
	if len(raw) == 0 {
		return unchanged
	}
	lowerMime := strings.ToLower(strings.TrimSpace(mimeType))
	if !strings.HasPrefix(lowerMime, "image/") || lowerMime == "image/svg+xml" {
		return unchanged
	}

	orientation := 1
	if lowerMime == "image/jpeg" || lowerMime == "image/jpg" || (len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xD8) {
		orientation = ReadJPEGExifOrientation(raw)
	}
	needsOrientationFix := orientation > 1
	exceedsModelMax := modelMaxBytes > 0 && int64(len(raw)) > modelMaxBytes
	triggerBytes := int64(policy.MinTriggerKB) * 1024
	if triggerBytes <= 0 {
		triggerBytes = 1024 * 1024
	}
	shouldCompressByPolicy := policy.Enabled && int64(len(raw)) >= triggerBytes
	if !needsOrientationFix && !exceedsModelMax && !shouldCompressByPolicy {
		return unchanged
	}

	cfg, format, cfgErr := image.DecodeConfig(bytes.NewReader(raw))
	if cfgErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return unchanged
	}
	unchanged.Width = cfg.Width
	unchanged.Height = cfg.Height
	if cfg.Width > compressMaxSourceSidePx || cfg.Height > compressMaxSourceSidePx || int64(cfg.Width)*int64(cfg.Height) > compressMaxSourcePixels {
		return unchanged
	}

	releaseSlot, slotErr := acquireImageDecodeSlot(ctx, decodeSlots)
	if slotErr != nil {
		return unchanged
	}
	defer releaseSlot()

	// 跳过多帧动态 GIF，避免静默截断为首帧静图。
	if format == "gif" || lowerMime == "image/gif" {
		if g, err := gif.DecodeAll(bytes.NewReader(raw)); err == nil && len(g.Image) > 1 {
			return unchanged
		}
	}

	src, _, decErr := image.Decode(bytes.NewReader(raw))
	if decErr != nil {
		return unchanged
	}
	if needsOrientationFix {
		src = ApplyExifOrientation(src, orientation)
	}

	maxSide := 0
	if policy.Enabled || exceedsModelMax {
		maxSide = policy.MaxLongSidePx
		if maxSide < compressMinFallbackSide {
			maxSide = 2048
		}
	}
	initialQuality := policy.JPEGQuality
	if initialQuality < 50 || initialQuality > 98 {
		initialQuality = compressDefaultQuality
	}

	hasAlpha := imageHasTransparency(src)
	var (
		encoded  []byte
		nextMime string
		finalW   int
		finalH   int
		ok       bool
	)
	if hasAlpha {
		encoded, nextMime, finalW, finalH, ok = compressAlphaImage(src, maxSide, initialQuality, modelMaxBytes)
	} else {
		encoded, nextMime, finalW, finalH, ok = compressOpaqueImage(src, maxSide, initialQuality, modelMaxBytes)
	}
	if !ok || len(encoded) == 0 {
		return unchanged
	}
	// 当仅需体积压缩（无 EXIF 旋转修正）且输出反而更大时安全回退原图；
	// 含 EXIF 旋转修正时即使体积接近或略大于原图也必须输出扶正后的像素（只要未突破模型硬上限）。
	if !needsOrientationFix && len(encoded) >= len(raw) {
		return unchanged
	}
	if needsOrientationFix && modelMaxBytes > 0 && int64(len(encoded)) > modelMaxBytes && int64(len(raw)) <= modelMaxBytes {
		// 极罕见情况下扶正后略超上限，再执行一次以 modelMaxBytes 为目标的对数压缩。
		if retryData, retryMime, retryW, retryH, retryOK := compressOpaqueImage(src, maxSide, initialQuality, modelMaxBytes); retryOK && int64(len(retryData)) <= modelMaxBytes {
			encoded, nextMime, finalW, finalH = retryData, retryMime, retryW, retryH
		}
	}
	return CompressedImageResult{
		Data:     encoded,
		MimeType: nextMime,
		Width:    finalW,
		Height:   finalH,
		Changed:  true,
	}
}

func compressAlphaImage(src image.Image, maxSide, initialQuality int, modelMaxBytes int64) ([]byte, string, int, int, bool) {
	encodePNG := func(img image.Image) ([]byte, bool) {
		var buf bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.DefaultCompression}
		if err := encoder.Encode(&buf, img); err != nil {
			return nil, false
		}
		return buf.Bytes(), true
	}

	resized := resizeImageToMaxSide(src, maxSide)
	best, ok := encodePNG(resized)
	if !ok {
		return nil, "", 0, 0, false
	}
	bestW, bestH := resized.Bounds().Dx(), resized.Bounds().Dy()
	if modelMaxBytes <= 0 || int64(len(best)) <= modelMaxBytes {
		return best, "image/png", bestW, bestH, true
	}

	// 透明图超模型上限时渐进缩边至最小边。
	fallbackSides := fallbackSideSteps(maxSide, bestW, bestH)
	smallestImg := resized
	for _, side := range fallbackSides {
		candImg := resizeImageToMaxSide(src, side)
		smallestImg = candImg
		cand, candOK := encodePNG(candImg)
		if !candOK {
			continue
		}
		if len(cand) < len(best) {
			best = cand
			bestW, bestH = candImg.Bounds().Dx(), candImg.Bounds().Dy()
		}
		if int64(len(best)) <= modelMaxBytes {
			return best, "image/png", bestW, bestH, true
		}
	}

	// 透明 PNG 缩至最小边仍超模型上限时，自动铺白底转为 JPEG 并用对数质量探针收敛。
	flattened := flattenImageOnWhite(smallestImg)
	if jpgData, jpgMime, jpgW, jpgH, jpgOK := compressOpaqueImage(flattened, 0, initialQuality, modelMaxBytes); jpgOK {
		if len(jpgData) < len(best) || int64(len(jpgData)) <= modelMaxBytes {
			return jpgData, jpgMime, jpgW, jpgH, true
		}
	}
	return best, "image/png", bestW, bestH, true
}

func compressOpaqueImage(src image.Image, maxSide, initialQuality int, modelMaxBytes int64) ([]byte, string, int, int, bool) {
	encodeJPEG := func(img image.Image, q int) ([]byte, bool) {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
			return nil, false
		}
		return buf.Bytes(), true
	}

	// 对单张确定分辨率的图像，先按基准质量 q0 探针编码，再用 0.97^steps 对数公式解析定位目标质量。
	fitQuality := func(img image.Image, q0 int) ([]byte, bool) {
		probe, ok := encodeJPEG(img, q0)
		if !ok {
			return nil, false
		}
		if modelMaxBytes <= 0 || int64(len(probe)) <= modelMaxBytes {
			return probe, true
		}
		best := probe
		curQ := q0
		curSize := len(probe)
		for round := 0; round < 2 && curQ > compressMinJPEGQuality && int64(curSize) > modelMaxBytes; round++ {
			target := float64(modelMaxBytes) * 0.95
			ratio := target / float64(curSize)
			if ratio >= 1 {
				break
			}
			steps := int(math.Ceil(math.Log(ratio) / math.Log(compressLogStepDecay)))
			if steps < 1 {
				steps = 1
			}
			nextQ := curQ - steps
			if nextQ < compressMinJPEGQuality {
				nextQ = compressMinJPEGQuality
			}
			if nextQ == curQ {
				break
			}
			cand, candOK := encodeJPEG(img, nextQ)
			if !candOK {
				break
			}
			curQ = nextQ
			curSize = len(cand)
			if len(cand) < len(best) {
				best = cand
			}
		}
		return best, true
	}

	resized := resizeImageToMaxSide(src, maxSide)
	best, ok := fitQuality(resized, initialQuality)
	if !ok {
		return nil, "", 0, 0, false
	}
	bestW, bestH := resized.Bounds().Dx(), resized.Bounds().Dy()
	if modelMaxBytes <= 0 || int64(len(best)) <= modelMaxBytes {
		return best, "image/jpeg", bestW, bestH, true
	}

	// 即使降至最低质量仍超模型上限，则按边长阶梯降采样并再次应用对数探针。
	for _, side := range fallbackSideSteps(maxSide, bestW, bestH) {
		candImg := resizeImageToMaxSide(src, side)
		cand, candOK := fitQuality(candImg, min(initialQuality, 80))
		if !candOK {
			continue
		}
		if len(cand) < len(best) {
			best = cand
			bestW, bestH = candImg.Bounds().Dx(), candImg.Bounds().Dy()
		}
		if int64(len(best)) <= modelMaxBytes {
			break
		}
	}
	return best, "image/jpeg", bestW, bestH, true
}

func fallbackSideSteps(maxSide, curW, curH int) []int {
	curLong := max(curW, curH)
	if maxSide > 0 && maxSide < curLong {
		curLong = maxSide
	}
	candidates := []int{1536, 1024, 768, compressMinFallbackSide}
	steps := make([]int, 0, len(candidates))
	for _, side := range candidates {
		if side < curLong {
			steps = append(steps, side)
		}
	}
	return steps
}

// flattenImageOnWhite 将带透明通道的图像铺在纯白背景上，供极端超限透明 PNG 安全降级为 JPEG。
func flattenImageOnWhite(src image.Image) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

func resizeImageToMaxSide(src image.Image, maxSide int) image.Image {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if maxSide <= 0 || (w <= maxSide && h <= maxSide) {
		return src
	}
	var dstW, dstH int
	if w >= h {
		dstW = maxSide
		dstH = max(1, int(int64(h)*int64(maxSide)/int64(w)))
	} else {
		dstH = maxSide
		dstW = max(1, int(int64(w)*int64(maxSide)/int64(h)))
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
	return dst
}

func imageHasTransparency(img image.Image) bool {
	if op, ok := img.(interface{ Opaque() bool }); ok {
		return !op.Opaque()
	}
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a < 0xffff {
				return true
			}
		}
	}
	return false
}
