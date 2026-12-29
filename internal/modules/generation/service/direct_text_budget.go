package service

const (
	// boostedStepMinOutputTokens 是空输出升级重试时的保底放宽输出上限。
	boostedStepMinOutputTokens = 8192
	// boostedStepHardCapOutputTokens 是空输出升级重试时防止失控消耗的服务端硬顶。
	boostedStepHardCapOutputTokens = 32768
)

// ResolveEffectiveStepMaxOutputTokens 计算同步文本模型步实际下发给上游的 MaxOutputTokens：
//   - 普通模式（boost=false）：遵循服务端单步上限 stepMaxOutputTokens，并裁剪请求值不超过该上限；
//   - 空输出升级模式（boost=true）：放宽至 min(max(stepMaxOutputTokens*2, 8192), modelCap, 32768)，
//     避免保守默认配置导致思考关掉后仍因输出预算不足而空返回或截断。
func ResolveEffectiveStepMaxOutputTokens(requested int, stepMaxOutputTokens int64, modelCap int, boost bool) int {
	if !boost {
		out := requested
		if stepMaxOutputTokens > 0 && (out <= 0 || int64(out) > stepMaxOutputTokens) {
			out = int(stepMaxOutputTokens)
		}
		if modelCap > 0 && out > modelCap {
			out = modelCap
		}
		return out
	}

	target := boostedStepMinOutputTokens
	if stepMaxOutputTokens > 0 {
		if doubled := int(stepMaxOutputTokens * 2); doubled > target {
			target = doubled
		}
	}
	if requested > target {
		target = requested
	}
	if target > boostedStepHardCapOutputTokens {
		target = boostedStepHardCapOutputTokens
	}
	if modelCap > 0 && target > modelCap {
		target = modelCap
	}
	return target
}
