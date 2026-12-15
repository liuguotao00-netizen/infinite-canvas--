package service

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
)

const audioMeasureTimeout = 30 * time.Second

var errFFmpegUnavailable = errors.New("服务端缺少 FFmpeg，暂时无法核实音频时长")

// measuredAudioOutput 优先用 ffmpeg 解码音频时长；ffmpeg 不可用或解码失败时退回结果里的 durationMs。
// 两者都没有时返回错误，调用方把账单标为待核对。
func measuredAudioOutput(task model.Task) (int64, error) {
	ms, data := audioOutputEvidence(task.ResultJSON)
	if len(data) > 0 {
		measured, err := measureAudioBytes(data)
		if err == nil && measured > 0 {
			return measured, nil
		}
	}
	if ms > 0 {
		return ms, nil
	}
	return 0, errors.New("音频时长无法确认，费用待核对")
}

func audioOutputEvidence(raw string) (int64, []byte) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	ms := parseAudioDurationMs(raw)
	var payload any
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return ms, nil
	}
	var nestedMs int64
	var data []byte
	collectAudioEvidence(payload, 0, &nestedMs, &data)
	if ms <= 0 {
		ms = nestedMs
	}
	return ms, data
}

func collectAudioEvidence(value any, depth int, ms *int64, data *[]byte) {
	if depth > 6 || value == nil {
		return
	}
	typed, ok := value.(map[string]any)
	if !ok {
		return
	}
	if *ms <= 0 {
		if n := durationFromAudioMap(typed); n > 0 {
			*ms = n
		}
	}
	if len(*data) == 0 {
		for _, key := range []string{"dataUrl", "url", "audio_url", "audioUrl"} {
			text, _ := typed[key].(string)
			if decoded, ok := decodeAudioDataURL(text); ok {
				*data = decoded
				break
			}
		}
	}
	for _, key := range []string{"audio", "response", "result", "output", "resource"} {
		if nested, exists := typed[key]; exists {
			collectAudioEvidence(nested, depth+1, ms, data)
		}
	}
	if audios, exists := typed["audios"].([]any); exists && len(audios) > 0 {
		collectAudioEvidence(audios[0], depth+1, ms, data)
	}
}

func durationFromAudioMap(values map[string]any) int64 {
	if n := numericField(values, "durationMs", "duration_ms"); n > 0 {
		return int64(n)
	}
	if n := numericField(values, "durationSeconds", "duration_seconds"); n > 0 {
		return int64(n * 1000)
	}
	if n := numericField(values, "duration"); n > 0 {
		if n > 3600 {
			return int64(n)
		}
		return int64(n * 1000)
	}
	return 0
}

func numericField(values map[string]any, keys ...string) float64 {
	if values == nil {
		return 0
	}
	for _, key := range keys {
		switch n := values[key].(type) {
		case float64:
			if n > 0 {
				return n
			}
		case int:
			if n > 0 {
				return float64(n)
			}
		case int64:
			if n > 0 {
				return float64(n)
			}
		case json.Number:
			parsed, err := n.Float64()
			if err == nil && parsed > 0 {
				return parsed
			}
		}
	}
	return 0
}

func decodeAudioDataURL(text string) ([]byte, bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(strings.ToLower(text), "data:") {
		return nil, false
	}
	header, payload, ok := strings.Cut(text, ",")
	if !ok || !strings.Contains(strings.ToLower(header), ";base64") {
		return nil, false
	}
	lower := strings.ToLower(header)
	if strings.Contains(lower, "image/") || strings.Contains(lower, "video/") {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
	if err != nil || len(raw) == 0 || len(raw) > 32<<20 {
		return nil, false
	}
	return raw, true
}

func measureAudioBytes(data []byte) (int64, error) {
	file, err := os.CreateTemp("", "mfncanvas-audio-*")
	if err != nil {
		return 0, err
	}
	name := file.Name()
	defer os.Remove(name)
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return 0, err
	}
	if err := file.Close(); err != nil {
		return 0, err
	}
	return measureAudioFile(name)
}

func measureAudioFile(path string) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), audioMeasureTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror",
		"-protocol_whitelist", "file", "-format_whitelist", "wav,mp3,flac,ogg,mov,matroska,webm,aac,aiff,amr,ac3,caf",
		"-i", path, "-map", "0:a:0", "-af", "asetpts=N/SR/TB", "-c:a", "pcm_s16le", "-f", "framecrc", "pipe:1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	var durationMs int64
	err = cmd.Start()
	if err == nil {
		durationMs = decodedAudioDurationMs(stdout)
		_, _ = io.Copy(io.Discard, stdout)
		err = cmd.Wait()
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return 0, errFFmpegUnavailable
		}
		if ctx.Err() != nil {
			return 0, errors.New("解码音频超时，暂时无法核实时长")
		}
		return 0, errors.New("音频内容不可解码，无法核实完整时长")
	}
	if durationMs <= 0 {
		return 0, errors.New("音频结果缺少有效时长")
	}
	return durationMs, nil
}

func decodedAudioDurationMs(report io.Reader) int64 {
	var numerator, denominator, ticks int64
	scanner := bufio.NewScanner(report)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if clock, ok := strings.CutPrefix(line, "#tb 0:"); ok {
			num, den, ok := strings.Cut(strings.TrimSpace(clock), "/")
			n, numErr := strconv.ParseInt(num, 10, 64)
			d, denErr := strconv.ParseInt(den, 10, 64)
			if !ok || numErr != nil || denErr != nil || n <= 0 || d <= 0 || denominator != 0 {
				return 0
			}
			numerator, denominator = n, d
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, ",", 5)
		if len(fields) != 5 || strings.TrimSpace(fields[0]) != "0" || denominator == 0 {
			return 0
		}
		packetTicks, err := strconv.ParseInt(strings.TrimSpace(fields[3]), 10, 64)
		if err != nil || packetTicks <= 0 || ticks > math.MaxInt64-packetTicks {
			return 0
		}
		ticks += packetTicks
	}
	if scanner.Err() != nil || ticks == 0 || numerator <= 0 || denominator <= 0 || ticks > math.MaxInt64/1000/numerator {
		return 0
	}
	return (ticks*numerator*1000-1)/denominator + 1
}
