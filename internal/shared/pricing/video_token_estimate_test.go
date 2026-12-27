package pricing

import "testing"

func TestEstimateVideoTokenUsage(t *testing.T) {
	est, err := EstimateVideoTokenUsage(VideoTokenEstimateInput{
		OutputSeconds: 5,
		Resolution:    "720p",
		AspectRatio:   "16:9",
		ModelName:     "doubao-seedance-2-0",
	})
	if err != nil {
		t.Fatalf("EstimateVideoTokenUsage: %v", err)
	}
	// 5 * 1280 * 720 * 24 / 1024 = 108000
	if est.FormulaTokens != 108000 {
		t.Fatalf("FormulaTokens = %d, want 108000", est.FormulaTokens)
	}
	// 108000 * 1.1 = 118800
	if est.ReservedTokens != 118800 {
		t.Fatalf("ReservedTokens = %d, want 118800", est.ReservedTokens)
	}
	if est.OutputWidth != 1280 || est.OutputHeight != 720 || est.DimensionsEstimated {
		t.Fatalf("unexpected dimensions: %+v", est)
	}

	// 包含参考视频 3.5 秒，且 1080p 9:16（明确指定 Seedance 2.0）
	estWithRef, err := EstimateVideoTokenUsage(VideoTokenEstimateInput{
		OutputSeconds:   5,
		ReferenceMillis: 3500,
		Resolution:      "1080p",
		AspectRatio:     "9:16",
		ModelName:       "doubao-seedance-2-0",
	})
	if err != nil {
		t.Fatalf("EstimateVideoTokenUsage with ref: %v", err)
	}
	// 8.5 * 1080 * 1920 * 24 / 1024 = 413100
	if estWithRef.FormulaTokens != 413100 || estWithRef.ReservedTokens != 454410 {
		t.Fatalf("with ref = %+v, want 413100 / 454410", estWithRef)
	}

	// 未知型号（空型号名）1080p 9:16 保守取 1.0 (1088x1920) 与 1.5 (1080x1920) 较大值：8.5 * 1088 * 1920 * 24 / 1024 = 416160
	estUnknown, err := EstimateVideoTokenUsage(VideoTokenEstimateInput{
		OutputSeconds:   5,
		ReferenceMillis: 3500,
		Resolution:      "1080p",
		AspectRatio:     "9:16",
	})
	if err != nil {
		t.Fatalf("EstimateVideoTokenUsage unknown model: %v", err)
	}
	if estUnknown.OutputWidth != 1088 || estUnknown.OutputHeight != 1920 || estUnknown.FormulaTokens != 416160 || estUnknown.ReservedTokens != 457776 {
		t.Fatalf("unknown model = %+v, want 1088x1920 / 416160 / 457776", estUnknown)
	}
}

func TestEstimateVideoTokenUsageSeedance25AndAdaptiveMaxArea(t *testing.T) {
	// seedance-2-5 480p 16:9 = 854x480；9:16 = 480x854
	est169, err := EstimateVideoTokenUsage(VideoTokenEstimateInput{
		OutputSeconds: 5, Resolution: "480p", AspectRatio: "16:9", ModelName: "doubao-seedance-2-5-260628",
	})
	if err != nil {
		t.Fatal(err)
	}
	if est169.OutputWidth != 854 || est169.OutputHeight != 480 || est169.DimensionsEstimated {
		t.Fatalf("seedance-2-5 480p 16:9 = %+v, want 854x480", est169)
	}
	est916, err := EstimateVideoTokenUsage(VideoTokenEstimateInput{
		OutputSeconds: 5, Resolution: "480p", AspectRatio: "9:16", ModelName: "seedance-2.5",
	})
	if err != nil {
		t.Fatal(err)
	}
	if est916.OutputWidth != 480 || est916.OutputHeight != 854 || est916.DimensionsEstimated {
		t.Fatalf("seedance-2.5 480p 9:16 = %+v, want 480x854", est916)
	}

	// adaptive / auto 取该分辨率档位最大面积
	for _, ratio := range []string{"adaptive", "auto"} {
		est720, err := EstimateVideoTokenUsage(VideoTokenEstimateInput{
			OutputSeconds: 5, Resolution: "720p", AspectRatio: ratio, ModelName: "doubao-seedance-2-0",
		})
		if err != nil {
			t.Fatal(err)
		}
		// 720p 1.5/2.0 最大面积为 4:3 (1112x834 = 927408 > 1280x720 = 921600)
		if est720.OutputWidth != 1112 || est720.OutputHeight != 834 || !est720.DimensionsEstimated {
			t.Fatalf("720p %s = %+v, want 1112x834 estimated", ratio, est720)
		}
		est1080, err := EstimateVideoTokenUsage(VideoTokenEstimateInput{
			OutputSeconds: 5, Resolution: "1080p", AspectRatio: ratio, ModelName: "doubao-seedance-2-0",
		})
		if err != nil {
			t.Fatal(err)
		}
		// 1080p 1.5/2.0 最大面积为 21:9 (2206x946 = 2086876)
		if est1080.OutputWidth != 2206 || est1080.OutputHeight != 946 || !est1080.DimensionsEstimated {
			t.Fatalf("1080p %s = %+v, want 2206x946 estimated", ratio, est1080)
		}
		// 未知型号 720p adaptive 取 1.0/1.5 合并表最大面积：1.0 21:9 (1504x640 = 962560)
		estUnknown720, err := EstimateVideoTokenUsage(VideoTokenEstimateInput{
			OutputSeconds: 5, Resolution: "720p", AspectRatio: ratio, ModelName: "custom-video-model",
		})
		if err != nil {
			t.Fatal(err)
		}
		if estUnknown720.OutputWidth != 1504 || estUnknown720.OutputHeight != 640 || !estUnknown720.DimensionsEstimated {
			t.Fatalf("unknown 720p %s = %+v, want 1504x640 estimated", ratio, estUnknown720)
		}
	}
}
