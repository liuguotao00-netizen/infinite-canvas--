package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// 媒体探测的唯一 ffprobe 入口：宽高（按显示旋转换算）、时长一次读出。
// 二进制通过 PATH 查找 ffprobe；未安装时调用方按「未知」降级，不伪造尺寸。

const (
	MediaProbeTimeout      = 20 * time.Second
	mediaProbeMaxDimension = 16384
)

var ErrMediaProbeUnavailable = errors.New("媒体探测依赖未安装（需要 ffprobe）")

type MediaProbeInfo struct {
	Width      int
	Height     int
	DurationMs int64
	Tags       map[string]string
}

func MediaProbeAvailable() bool {
	_, err := exec.LookPath("ffprobe")
	return err == nil
}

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

func ProbeInfoEmpty(info MediaProbeInfo) bool {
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
