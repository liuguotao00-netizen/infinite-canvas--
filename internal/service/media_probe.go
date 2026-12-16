package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
)

// 媒体探测的唯一 ffprobe 入口：宽高（按显示旋转换算）、时长一次读出。
// 二进制通过 PATH 查找 ffprobe；未安装时调用方按「未知」降级，不伪造尺寸。

const (
	mediaProbeTimeout      = 20 * time.Second
	mediaProbeMaxDimension = 16384
)

var errMediaProbeUnavailable = errors.New("媒体探测依赖未安装（需要 ffprobe）")

type mediaProbeInfo struct {
	Width      int
	Height     int
	DurationMs int64
	Tags       map[string]string
}

func mediaProbeAvailable() bool {
	_, err := exec.LookPath("ffprobe")
	return err == nil
}

func probeMediaFile(ctx context.Context, path string) (mediaProbeInfo, error) {
	if strings.TrimSpace(path) == "" {
		return mediaProbeInfo{}, errors.New("媒体路径为空")
	}
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return mediaProbeInfo{}, errMediaProbeUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, mediaProbeTimeout)
	defer cancel()
	output, err := hideCommandWindow(exec.CommandContext(ctx, bin,
		"-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height:stream_side_data_list:format=duration:format_tags",
		"-of", "json", path)).Output()
	if err != nil {
		return mediaProbeInfo{}, fmt.Errorf("媒体探测失败：%w", err)
	}
	return parseMediaProbeOutput(output)
}

func parseMediaProbeOutput(raw []byte) (mediaProbeInfo, error) {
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
		return mediaProbeInfo{}, fmt.Errorf("媒体探测结果无效：%w", err)
	}
	info := mediaProbeInfo{Tags: document.Format.Tags}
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

func probeMediaBytes(ctx context.Context, data []byte) (mediaProbeInfo, error) {
	if len(data) == 0 {
		return mediaProbeInfo{}, errors.New("媒体内容为空")
	}
	file, err := os.CreateTemp("", "mfncanvas-probe-*")
	if err != nil {
		return mediaProbeInfo{}, err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return mediaProbeInfo{}, err
	}
	if err := file.Close(); err != nil {
		return mediaProbeInfo{}, err
	}
	return probeMediaFile(ctx, file.Name())
}

func applyStoredMediaProbe(resource *model.Resource, data []byte) {
	if resource == nil || (resource.Kind != "video" && resource.Kind != "audio") {
		return
	}
	needsSize := resource.Kind == "video" && (resource.Width <= 0 || resource.Height <= 0)
	needsDuration := resource.DurationMs <= 0
	if !needsSize && !needsDuration {
		return
	}
	if !mediaProbeAvailable() {
		return
	}
	var info mediaProbeInfo
	var err error
	if resourceStoredLocally(resource.Provider) && strings.TrimSpace(resource.ObjectKey) != "" {
		if path, pathErr := localObjectPath(resource.ObjectKey); pathErr == nil {
			info, err = probeMediaFile(context.Background(), path)
		} else {
			err = pathErr
		}
	}
	if (err != nil || probeInfoEmpty(info)) && len(data) > 0 {
		info, err = probeMediaBytes(context.Background(), data)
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

func probeInfoEmpty(info mediaProbeInfo) bool {
	return info.Width <= 0 && info.Height <= 0 && info.DurationMs <= 0
}

func mediaProbeTag(tags map[string]string, key string) string {
	if value, ok := tags[key]; ok {
		return value
	}
	for name, value := range tags {
		if strings.EqualFold(name, key) {
			return value
		}
	}
	return ""
}
