package pricing

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// VideoTokenEstimate 区分上游官方像素帧率公式估算与 10% 预占缓冲；
// 当上游未返回真实 token 用量时，该快照可作为计费依据。
type VideoTokenEstimate struct {
	FormulaTokens              int64   `json:"formulaTokens"`
	ReservedTokens             int64   `json:"reservedTokens"`
	OutputWidth                int64   `json:"outputWidth"`
	OutputHeight               int64   `json:"outputHeight"`
	FramesPerSecond            int64   `json:"framesPerSecond"`
	OutputSeconds              int64   `json:"outputSeconds"`
	ReferenceSeconds           float64 `json:"referenceSeconds"`
	ReferenceDurationEstimated bool    `json:"referenceDurationEstimated"`
	DimensionsEstimated        bool    `json:"dimensionsEstimated"`
	ReservationMarginPercent   int64   `json:"reservationMarginPercent"`
}

// VideoTokenEstimateInput 描述视频 Token 估算所需的纯业务参数，不依赖任何 HTTP/DB 结构。
type VideoTokenEstimateInput struct {
	OutputSeconds              int64
	ReferenceMillis            int64
	ReferenceDurationEstimated bool
	Resolution                 string
	AspectRatio                string
	ModelName                  string
}

type videoDimensions struct{ width, height int64 }

// seedanceVideoDimensions 返回 Seedance 1.5/2.0 官方分辨率×画幅像素表（不依赖包级可变 map）。
func seedanceVideoDimensions(tier string) []videoDimensions {
	switch tier {
	case "480p":
		return []videoDimensions{{864, 496}, {752, 560}, {640, 640}, {560, 752}, {496, 864}, {992, 432}}
	case "720p":
		return []videoDimensions{{1280, 720}, {1112, 834}, {960, 960}, {834, 1112}, {720, 1280}, {1470, 630}}
	case "1080p":
		return []videoDimensions{{1920, 1080}, {1664, 1248}, {1440, 1440}, {1248, 1664}, {1080, 1920}, {2206, 946}}
	case "2160p":
		return []videoDimensions{{3840, 2160}, {3326, 2494}, {2880, 2880}, {2494, 3326}, {2160, 3840}, {4398, 1886}}
	default:
		return nil
	}
}

// seedance25VideoDimensions 返回 Seedance 2.5 官方分辨率×画幅像素表（480p 16:9/9:16 为 854x480/480x854）。
func seedance25VideoDimensions(tier string) []videoDimensions {
	if tier == "480p" {
		return []videoDimensions{{854, 480}, {752, 560}, {640, 640}, {560, 752}, {480, 854}, {992, 432}}
	}
	return seedanceVideoDimensions(tier)
}

func seedance10VideoDimensions(tier string) []videoDimensions {
	switch tier {
	case "480p":
		return []videoDimensions{{864, 480}, {736, 544}, {640, 640}, {544, 736}, {480, 864}, {960, 416}}
	case "720p":
		return []videoDimensions{{1248, 704}, {1120, 832}, {960, 960}, {832, 1120}, {704, 1248}, {1504, 640}}
	case "1080p":
		return []videoDimensions{{1920, 1088}, {1664, 1248}, {1440, 1440}, {1248, 1664}, {1088, 1920}, {2176, 928}}
	default:
		return nil
	}
}

func seedanceModelFamily(modelName string) string {
	lower := strings.ToLower(strings.TrimSpace(modelName))
	switch {
	case strings.Contains(lower, "seedance-2-5") || strings.Contains(lower, "seedance-2.5"):
		return "2.5"
	case strings.Contains(lower, "seedance-1-0") || strings.Contains(lower, "seedance-1.0"):
		return "1.0"
	case strings.Contains(lower, "seedance-1-5") || strings.Contains(lower, "seedance-1.5") ||
		strings.Contains(lower, "seedance-2-0") || strings.Contains(lower, "seedance-2.0"):
		return "1.5"
	default:
		return "unknown"
	}
}

func maxAreaDimensions(candidates ...videoDimensions) videoDimensions {
	best := candidates[0]
	bestArea := best.width * best.height
	for _, candidate := range candidates[1:] {
		if area := candidate.width * candidate.height; area > bestArea {
			best = candidate
			bestArea = area
		}
	}
	return best
}

func aspectRatioIndex(ratio string) int {
	switch strings.ToLower(strings.TrimSpace(ratio)) {
	case "16:9":
		return 0
	case "4:3":
		return 1
	case "1:1":
		return 2
	case "3:4":
		return 3
	case "9:16":
		return 4
	case "21:9":
		return 5
	default:
		return -1
	}
}

func normalizeVideoResolutionTier(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "480p", "480":
		return "480p"
	case "720p", "720", "hd":
		return "720p"
	case "1080p", "1080", "fhd":
		return "1080p"
	case "1440p", "2k":
		return "1440p"
	case "2160p", "4k", "uhd":
		return "2160p"
	default:
		return v
	}
}

func parseExplicitVideoPixels(raw string) (videoDimensions, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	wStr, hStr, ok := strings.Cut(v, "x")
	if !ok {
		wStr, hStr, ok = strings.Cut(v, "*")
	}
	if !ok {
		return videoDimensions{}, false
	}
	w, errW := strconv.ParseInt(strings.TrimSpace(wStr), 10, 64)
	h, errH := strconv.ParseInt(strings.TrimSpace(hStr), 10, 64)
	if errW != nil || errH != nil || w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return videoDimensions{}, false
	}
	return videoDimensions{width: w, height: h}, true
}

func parseAspectRatioParts(raw string) (int64, int64, bool) {
	wStr, hStr, ok := strings.Cut(strings.TrimSpace(raw), ":")
	if !ok {
		return 0, 0, false
	}
	w, errW := strconv.ParseInt(strings.TrimSpace(wStr), 10, 64)
	h, errH := strconv.ParseInt(strings.TrimSpace(hStr), 10, 64)
	if errW != nil || errH != nil || w <= 0 || h <= 0 || w > 100 || h > 100 {
		return 0, 0, false
	}
	return w, h, true
}

func resolveVideoBillingDimensions(resolution, ratio, modelName string) (videoDimensions, bool) {
	if explicit, ok := parseExplicitVideoPixels(ratio); ok {
		return explicit, false
	}
	if explicit, ok := parseExplicitVideoPixels(resolution); ok {
		return explicit, false
	}
	tier := normalizeVideoResolutionTier(resolution)
	if tier == "" {
		tier = "720p"
	}
	idx := aspectRatioIndex(ratio)
	var tables [][]videoDimensions
	switch seedanceModelFamily(modelName) {
	case "2.5":
		if table := seedance25VideoDimensions(tier); len(table) > 0 {
			tables = append(tables, table)
		}
	case "1.0":
		if table := seedance10VideoDimensions(tier); len(table) > 0 {
			tables = append(tables, table)
		}
	case "1.5":
		if table := seedanceVideoDimensions(tier); len(table) > 0 {
			tables = append(tables, table)
		}
	default:
		// 未知型号保守取 Seedance 1.0 与 1.5 两张像素表的较大面积，防止预占不足。
		if table := seedanceVideoDimensions(tier); len(table) > 0 {
			tables = append(tables, table)
		}
		if table := seedance10VideoDimensions(tier); len(table) > 0 {
			tables = append(tables, table)
		}
	}
	if len(tables) > 0 {
		if idx >= 0 {
			var matched []videoDimensions
			for _, table := range tables {
				if idx < len(table) {
					matched = append(matched, table[idx])
				}
			}
			if len(matched) > 0 {
				return maxAreaDimensions(matched...), false
			}
		}
		// adaptive / auto 或未指定画幅时，取该分辨率档位全部支持画幅中的最大面积，并标记 DimensionsEstimated。
		var all []videoDimensions
		for _, table := range tables {
			all = append(all, table...)
		}
		return maxAreaDimensions(all...), true
	}
	shortSide := int64(720)
	switch tier {
	case "480p":
		shortSide = 480
	case "720p":
		shortSide = 720
	case "1080p":
		shortSide = 1080
	case "1440p":
		shortSide = 1440
	case "2160p":
		shortSide = 2160
	}
	rw, rh, ok := parseAspectRatioParts(ratio)
	if !ok {
		rw, rh = 16, 9
	}
	var w, h int64
	if rw >= rh {
		h = shortSide
		w = (shortSide*rw + rh/2) / rh
	} else {
		w = shortSide
		h = (shortSide*rh + rw/2) / rw
	}
	return videoDimensions{width: w, height: h}, true
}

// EstimateVideoTokenUsage 使用官方像素×帧率公式计算视频 Token 估算值与 10% 预占量：
// FormulaTokens = ceil((outputMillis + referenceMillis) * W * H * 24 / 1_024_000)
// ReservedTokens = ceil(FormulaTokens * 110 / 100)
// 全程采用 big.Int 防中间乘积 int64 溢出。
func EstimateVideoTokenUsage(input VideoTokenEstimateInput) (*VideoTokenEstimate, error) {
	if input.OutputSeconds <= 0 {
		return nil, fmt.Errorf("视频 Token 预估需要有效的正整数生成时长")
	}
	if input.ReferenceMillis < 0 {
		return nil, fmt.Errorf("参考视频时长不能为负数")
	}
	const fps, margin = int64(24), int64(10)
	dims, dimsEstimated := resolveVideoBillingDimensions(input.Resolution, input.AspectRatio, input.ModelName)

	totalMillis := new(big.Int).Add(
		new(big.Int).Mul(big.NewInt(input.OutputSeconds), big.NewInt(1000)),
		big.NewInt(input.ReferenceMillis),
	)
	pixels := new(big.Int).Mul(big.NewInt(dims.width), big.NewInt(dims.height))
	numerator := new(big.Int).Mul(totalMillis, pixels)
	numerator.Mul(numerator, big.NewInt(fps))
	denom := big.NewInt(1_024_000)
	numerator.Add(numerator, big.NewInt(1_023_999))
	formulaBig := new(big.Int).Quo(numerator, denom)
	if !formulaBig.IsInt64() || formulaBig.Int64() <= 0 || formulaBig.Int64() > math.MaxInt64/110 {
		return nil, fmt.Errorf("视频 Token 预估用量超出支持范围")
	}
	formulaTokens := formulaBig.Int64()
	reservedTokens := (formulaTokens*(100+margin) + 99) / 100
	return &VideoTokenEstimate{
		FormulaTokens:              formulaTokens,
		ReservedTokens:             reservedTokens,
		OutputWidth:                dims.width,
		OutputHeight:               dims.height,
		FramesPerSecond:            fps,
		OutputSeconds:              input.OutputSeconds,
		ReferenceSeconds:           float64(input.ReferenceMillis) / 1000,
		ReferenceDurationEstimated: input.ReferenceDurationEstimated,
		DimensionsEstimated:        dimsEstimated,
		ReservationMarginPercent:   margin,
	}, nil
}
