package smartcontrol

import (
	"github.com/TIANLI0/THRM/internal/temperature"
	"github.com/TIANLI0/THRM/internal/types"
)

// CalculateTargetRPM 以基础曲线加学习偏移计算目标转速。
func CalculateTargetRPM(currentTemp int, curve []types.FanCurvePoint, cfg types.SmartControlConfig) int {
	if len(curve) == 0 {
		return 0
	}

	offsets := cfg.LearnedOffsets
	if !cfg.Learning {
		offsets = nil
	} else if biased, updated := constrainOffsetsToLearningBias(offsets, cfg.LearningBias); updated {
		offsets = biased
	}
	effectiveCurve := buildEffectiveCurve(curve, offsets, effectiveOffsetCap(cfg))
	rpm := temperature.CalculateTargetRPM(currentTemp, effectiveCurve)
	if cfg.Learning {
		// 旧的静音偏移在接近目标时逐步退出，到达目标时至少按基础曲线
		// 散热。对插值后的转速处理，目标温度不必刚好落在曲线点上。
		base := temperature.CalculateTargetRPM(currentTemp, curve)
		if rpm < base {
			band := comfortBandWidth(cfg)
			headroom := clampInt(targetTempCeiling(cfg)-currentTemp, 0, band)
			rpm = base - (base-rpm)*headroom/band
			// 含停转点的斜坡可能在两个曲线点之间穿过低转速区。
			rpm = max(rpm, min(base, learningMinRPM))
		}
	}
	if rpm <= 0 {
		return 0
	}

	leftMin, rightMax := GetCurveRPMBounds(curve)
	return clampInt(rpm, leftMin, rightMax)
}

// buildEffectiveCurve 把基础曲线与学习偏移合成有效曲线。
func buildEffectiveCurve(curve []types.FanCurvePoint, offsets []int, cap int) []types.FanCurvePoint {
	out := make([]types.FanCurvePoint, len(curve))
	leftMin, rightMax := GetCurveRPMBounds(curve)
	for i, p := range curve {
		off := 0
		if i < len(offsets) {
			off = offsets[i]
		}
		off = clampOffsetForPoint(off, p.RPM, leftMin, rightMax, cap)
		out[i] = types.FanCurvePoint{
			Temperature: p.Temperature,
			RPM:         clampInt(p.RPM+off, leftMin, rightMax),
		}
	}
	enforceNonDecreasingRPM(out)
	return out
}

// ApplyRampLimit 应用升降速限幅
func ApplyRampLimit(targetRPM, lastRPM, upLimit, downLimit int) int {
	if targetRPM > lastRPM {
		return min(lastRPM+upLimit, targetRPM)
	}
	if targetRPM < lastRPM {
		return max(lastRPM-downLimit, targetRPM)
	}
	return targetRPM
}
