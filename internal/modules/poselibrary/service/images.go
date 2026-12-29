package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"mfncanvas/internal/platform/kernel"
)

// validatedImage 表示通过格式与尺寸安全校验的图片载荷。
type validatedImage struct {
	data   []byte
	mime   string
	width  int
	height int
}

// inspectImage 仅允许 JPEG/PNG/WebP，并在全量像素解码前先校验图片头宽高与总像素上限，防止大图 OOM。
func inspectImage(data []byte) (validatedImage, error) {
	if len(data) == 0 {
		return validatedImage{}, kernel.BadRequest("图片内容为空")
	}
	mimeType := http.DetectContentType(data)
	switch mimeType {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return validatedImage{}, kernel.BadRequest("姿势图只支持 JPEG、PNG 或 WebP")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return validatedImage{}, kernel.BadRequest("图片文件无法识别")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageEdge || cfg.Height > maxImageEdge || cfg.Width*cfg.Height > maxImagePixels {
		return validatedImage{}, kernel.BadRequest(fmt.Sprintf("图片尺寸须在 %d×%d 以内", maxImageEdge, maxImageEdge))
	}
	return validatedImage{
		data:   data,
		mime:   mimeType,
		width:  cfg.Width,
		height: cfg.Height,
	}, nil
}

// makeThumbnail 将原图等比缩放至最长边不超过 480px，透明背景铺白底并编码为 JPEG。
func makeThumbnail(original validatedImage) (validatedImage, error) {
	src, _, err := image.Decode(bytes.NewReader(original.data))
	if err != nil {
		return validatedImage{}, kernel.BadRequest("图片文件无法解码")
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if longest := max(width, height); longest > thumbEdge {
		width = max(1, width*thumbEdge/longest)
		height = max(1, height*thumbEdge/longest)
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return validatedImage{}, err
	}
	return validatedImage{
		data:   buf.Bytes(),
		mime:   "image/jpeg",
		width:  width,
		height: height,
	}, nil
}

func imageExtension(mimeType string) string {
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	default:
		return ".jpg"
	}
}

func poseObjectKey(itemID, variant, mimeType string) string {
	return "pose-library/items/" + itemID + "/" + variant + imageExtension(mimeType)
}

func (s *Service) putPoseObjects(ctx context.Context, itemID string, original, thumb validatedImage) (string, string, error) {
	if s.objects == nil {
		return "", "", errors.New("姿势库对象存储未初始化")
	}
	imageKey, err := s.objects.PutSystemObject(ctx, poseObjectKey(itemID, "image", original.mime), original.mime, original.data)
	if err != nil {
		return "", "", err
	}
	thumbKey, err := s.objects.PutSystemObject(ctx, poseObjectKey(itemID, "thumb", thumb.mime), thumb.mime, thumb.data)
	if err != nil {
		_ = s.objects.DeleteSystemObject(ctx, imageKey)
		return "", "", err
	}
	return imageKey, thumbKey, nil
}

func (s *Service) deletePoseObjectsBestEffort(ctx context.Context, keys ...string) {
	if s.objects == nil {
		return
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if err := s.objects.DeleteSystemObject(ctx, key); err != nil && s.logger != nil {
			s.logger.Warn("delete pose library storage object failed", "key", key, "err", err)
		}
	}
}
