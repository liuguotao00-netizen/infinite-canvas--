package application

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"

	"mfncanvas/internal/platform/config"
)

// PrepareCanvasVideoFFmpeg 解析服务端可用的 ffmpeg 可执行路径：
// 严格按 CANVAS_VIDEO_FFMPEG_PATH → FFMPEG_PATH → 系统 PATH 顺序查找，
// 绝不在容器只读文件系统或项目根目录 .cache 中创建目录、锁文件或自动下载二进制。
func (svc MediaClient) PrepareCanvasVideoFFmpeg(ctx context.Context) (string, error) {
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	for _, candidate := range []struct {
		envName string
		value   string
	}{
		{envName: "CANVAS_VIDEO_FFMPEG_PATH", value: strings.TrimSpace(config.Cfg.CanvasVideoFFmpegPath)},
		{envName: "FFMPEG_PATH", value: strings.TrimSpace(config.Cfg.FFmpegPath)},
	} {
		if candidate.value == "" {
			continue
		}
		if !filepath.IsAbs(candidate.value) {
			return "", errors.New(candidate.envName + " 必须使用绝对路径")
		}
		return exec.LookPath(candidate.value)
	}
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		return path, nil
	}
	return "", errors.New("未找到可用的 ffmpeg 可执行文件，请配置 FFMPEG_PATH/CANVAS_VIDEO_FFMPEG_PATH 或安装系统 ffmpeg")
}
