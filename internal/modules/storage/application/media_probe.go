package application

import (
	"context"
	"errors"
	"fmt"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"os"
	"os/exec"
	"strings"
)

// 媒体探测的唯一 ffprobe 入口：宽高（按显示旋转换算）、时长一次读出。
// 二进制通过 PATH 查找 ffprobe；未安装时调用方按「未知」降级，不伪造尺寸。

func probeMediaFile(ctx context.Context, path string) (storagesvc.MediaProbeInfo, error) {
	if strings.TrimSpace(path) == "" {
		return storagesvc.MediaProbeInfo{}, errors.New("媒体路径为空")
	}
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return storagesvc.MediaProbeInfo{}, storagesvc.ErrMediaProbeUnavailable
	}
	// 探针可能来自请求或 worker；缺失 ctx 时仍用同一超时上界，禁止无界后台执行。
	ctx = kernel.EnsureContext(ctx)
	ctx, cancel := context.WithTimeout(ctx, storagesvc.MediaProbeTimeout)
	defer cancel()
	output, err := hideCommandWindow(exec.CommandContext(ctx, bin,
		"-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height:stream_side_data_list:format=duration:format_tags",
		"-of", "json", path)).Output()
	if err != nil {
		return storagesvc.MediaProbeInfo{}, fmt.Errorf("媒体探测失败：%w", err)
	}
	return storagesvc.ParseMediaProbeOutput(output)
}

func probeMediaBytes(ctx context.Context, data []byte) (storagesvc.MediaProbeInfo, error) {
	if len(data) == 0 {
		return storagesvc.MediaProbeInfo{}, errors.New("媒体内容为空")
	}
	file, err := os.CreateTemp("", "mfncanvas-probe-*")
	if err != nil {
		return storagesvc.MediaProbeInfo{}, err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return storagesvc.MediaProbeInfo{}, err
	}
	if err := file.Close(); err != nil {
		return storagesvc.MediaProbeInfo{}, err
	}
	return probeMediaFile(ctx, file.Name())
}

func applyStoredMediaProbe(resource *storagedto.Resource, data []byte) {
	ApplyStoredMediaProbeWithSource(resource, data, "")
}

// applyStoredMediaProbeWithSource 优先探测本机已落盘文件或调用方提供的源文件路径，避免云存储场景回读整包字节。
func ApplyStoredMediaProbeWithSource(resource *storagedto.Resource, data []byte, sourcePath string) {
	if resource == nil || (resource.Kind != "video" && resource.Kind != "audio") {
		return
	}
	needsSize := resource.Kind == "video" && (resource.Width <= 0 || resource.Height <= 0)
	needsDuration := resource.DurationMs <= 0
	if !needsSize && !needsDuration {
		return
	}
	if !storagesvc.MediaProbeAvailable() {
		return
	}
	var info storagesvc.MediaProbeInfo
	var err error
	if storagesvc.ResourceStoredLocally(resource.Provider) && strings.TrimSpace(resource.ObjectKey) != "" {
		if path, pathErr := storagesvc.LocalObjectPath(resource.ObjectKey); pathErr == nil {
			probeCtx, cancelProbe := kernel.BoundedContext(30 * time.Second)
			info, err = probeMediaFile(probeCtx, path)
			cancelProbe()
		} else {
			err = pathErr
		}
	}
	if (err != nil || storagesvc.ProbeInfoEmpty(info)) && strings.TrimSpace(sourcePath) != "" {
		probeCtx, cancelProbe := kernel.BoundedContext(30 * time.Second)
		info, err = probeMediaFile(probeCtx, sourcePath)
		cancelProbe()
	}
	if (err != nil || storagesvc.ProbeInfoEmpty(info)) && len(data) > 0 {
		probeCtx, cancelProbe := kernel.BoundedContext(30 * time.Second)
		info, err = probeMediaBytes(probeCtx, data)
		cancelProbe()
	}
	if err != nil {
		return
	}
	if needsSize && info.Width > 0 && info.Height > 0 {
		resource.Width, resource.Height = info.Width, info.Height
	}
	if needsDuration && info.DurationMs > 0 {
		resource.DurationMs = info.DurationMs
	}
}
