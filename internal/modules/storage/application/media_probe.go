package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
)

// MediaClient 持有出站连接池并承载服务端媒体处理入口（如 FFmpeg 路径解析）。
type MediaClient struct{ Pool *outbound.Pool }

const (
	// MediaProbeTimeout 是 ffprobe 单次探测的硬超时上界。
	MediaProbeTimeout      = 20 * time.Second
	mediaProbeMaxDimension = 16384
	mediaProbeFormats      = "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,mpeg,ogg,mp3,wav,flac,aac,aiff,amr,ac3,caf"
)

// ErrMediaProbeUnavailable 表示服务端未安装或未配置可用的 ffprobe 可执行文件。
var ErrMediaProbeUnavailable = errors.New("媒体探测依赖未安装（需要 ffprobe）")

// MediaProbeInfo 是媒体文件探测结果（宽高已按显示旋转角换算）。
type MediaProbeInfo struct {
	Width      int
	Height     int
	DurationMs int64
	Tags       map[string]string
}

// 媒体探测的唯一 ffprobe 入口：宽高（按显示旋转换算）、时长一次读出。
// 优先使用 FFPROBE_PATH，其次通过系统 PATH 查找 ffprobe；绝不向 .cache 下载落盘，未安装时按「未知」降级。
func resolveFFprobeBinary() (string, error) {
	if configured := strings.TrimSpace(config.Cfg.FFprobePath); configured != "" {
		if !filepath.IsAbs(configured) {
			return "", ErrMediaProbeUnavailable
		}
		return exec.LookPath(configured)
	}
	return exec.LookPath("ffprobe")
}

// MediaProbeAvailable 判断当前环境是否存在可用的 ffprobe。
func MediaProbeAvailable() bool {
	_, err := resolveFFprobeBinary()
	return err == nil
}

func probeMediaFile(ctx context.Context, path string) (MediaProbeInfo, error) {
	if strings.TrimSpace(path) == "" {
		return MediaProbeInfo{}, errors.New("媒体路径为空")
	}
	bin, err := resolveFFprobeBinary()
	if err != nil {
		return MediaProbeInfo{}, ErrMediaProbeUnavailable
	}
	// 探针可能来自请求或 worker；缺失 ctx 时仍用同一超时上界，禁止无界后台执行。
	ctx = kernel.EnsureContext(ctx)
	ctx, cancel := context.WithTimeout(ctx, MediaProbeTimeout)
	defer cancel()
	output, err := hideCommandWindow(exec.CommandContext(ctx, bin,
		"-v", "error",
		"-protocol_whitelist", "file,pipe",
		"-format_whitelist", mediaProbeFormats,
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height:stream_side_data_list:format=duration:format_tags",
		"-of", "json", path)).Output()
	if err != nil {
		return MediaProbeInfo{}, fmt.Errorf("媒体探测失败：%w", err)
	}
	return ParseMediaProbeOutput(output)
}

// ParseMediaProbeOutput 解析 ffprobe JSON 输出并换算旋转角后的真实宽高与毫秒时长。
func ParseMediaProbeOutput(raw []byte) (MediaProbeInfo, error) {
	var document struct {
		Streams []struct {
			Width        int `json:"width"`
			Height       int `json:"height"`
			SideDataList []struct {
				Rotation *float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return MediaProbeInfo{}, fmt.Errorf("媒体探测结果无效：%w", err)
	}
	info := MediaProbeInfo{Tags: document.Format.Tags}
	if len(document.Streams) > 0 {
		stream := document.Streams[0]
		if stream.Width > 0 && stream.Height > 0 && stream.Width <= mediaProbeMaxDimension && stream.Height <= mediaProbeMaxDimension {
			info.Width, info.Height = stream.Width, stream.Height
			for _, side := range stream.SideDataList {
				if side.Rotation != nil && int(math.Abs(math.Round(*side.Rotation)))%180 == 90 {
					info.Width, info.Height = info.Height, info.Width
					break
				}
			}
		}
	}
	if seconds, err := strconv.ParseFloat(strings.TrimSpace(document.Format.Duration), 64); err == nil && seconds > 0 && !math.IsNaN(seconds) && !math.IsInf(seconds, 0) {
		info.DurationMs = int64(math.Ceil(seconds * 1000))
	}
	return info, nil
}

// ProbeInfoEmpty 判断媒体探测结果是否完全为空。
func ProbeInfoEmpty(info MediaProbeInfo) bool {
	return info.Width <= 0 && info.Height <= 0 && info.DurationMs <= 0
}

func probeMediaBytes(ctx context.Context, data []byte) (MediaProbeInfo, error) {
	if len(data) == 0 {
		return MediaProbeInfo{}, errors.New("媒体内容为空")
	}
	file, err := os.CreateTemp("", "mfncanvas-probe-*")
	if err != nil {
		return MediaProbeInfo{}, err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return MediaProbeInfo{}, err
	}
	if err := file.Close(); err != nil {
		return MediaProbeInfo{}, err
	}
	return probeMediaFile(ctx, file.Name())
}

func applyStoredMediaProbe(resource *storagedto.Resource, data []byte) {
	ApplyStoredMediaProbeWithSource(resource, data, "")
}

// ApplyStoredMediaProbeWithSource 优先探测本机已落盘文件或调用方提供的源文件路径，避免云存储场景回读整包字节。
func ApplyStoredMediaProbeWithSource(resource *storagedto.Resource, data []byte, sourcePath string) {
	if resource == nil || (resource.Kind != "video" && resource.Kind != "audio") {
		return
	}
	needsSize := resource.Kind == "video" && (resource.Width <= 0 || resource.Height <= 0)
	needsDuration := resource.DurationMs <= 0
	if !needsSize && !needsDuration {
		return
	}
	if !MediaProbeAvailable() {
		return
	}
	var info MediaProbeInfo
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
	if (err != nil || ProbeInfoEmpty(info)) && strings.TrimSpace(sourcePath) != "" {
		probeCtx, cancelProbe := kernel.BoundedContext(30 * time.Second)
		info, err = probeMediaFile(probeCtx, sourcePath)
		cancelProbe()
	}
	if (err != nil || ProbeInfoEmpty(info)) && len(data) > 0 {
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
