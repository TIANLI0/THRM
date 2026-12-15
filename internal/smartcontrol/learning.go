package smartcontrol

import (
	"github.com/TIANLI0/THRM/internal/types"
)

// 稳态学习与转速寻优。
const (
	hardOffsetCap = 600
	// 冷却效率估计与转速寻优相关常量。
	effHistoryLen    = 6      // 每个温度桶保留的稳态 (转速,温度) 样本数
	minRPMSpanForEff = 200    // 估计冷却效率所需的最小转速跨度 (RPM)
	effFloorPerRPM   = 0.0008 // 冷却效率下限 (°C/RPM)，防止步长发散
	effCeilPerRPM    = 0.05   // 冷却效率上限 (°C/RPM)
	defaultEffPerRPM = 0.008  // 无历史时的保守冷却效率 (≈0.8°C/100RPM)
	maxLearnStep     = 80     // 单次学习的最大转速调整 (RPM)
	learnStepDeadRPM = 20     // 小于此调整量则忽略，避免抖动
	minSafetyStep    = 20     // 温度超目标时的最小降温步长 (RPM)
	defaultTargetTmp = 70     // TargetTemp 未配置时的回退目标温度 (°C)

	eqConsistencyBand = 3 // °C；新旧平衡点热学矛盾超过该值视为负载已变化

	// 噪音档案（麦克风实测转速-噪音曲线）相关常量。
	noiseProfileMinPoints  = 3   // 少于该点数不足以估计局部斜率
	noiseProfileMinSpanRPM = 500 // 档案覆盖的最小转速跨度
	noiseProfileMinRiseDB  = 1.0 // 全程噪音上升低于该值视为测量无效
	noiseGainRawMin        = 0.3 // 局部/平均斜率比的下限
	noiseGainRawMax        = 2.0 // 局部/平均斜率比的上限
	noiseGainMin           = 0.4 // 最终降速增益下限
	noiseGainMax           = 1.8 // 最终降速增益上限
	noiseWeightBaseline    = 4.0 // NoiseWeight 默认值，作为增益强度基准
)

// alphaFromLearnRate 把 1..10 的 LearnRate 映射成反馈系数。
func alphaFromLearnRate(learnRate int) float64 {
	if learnRate < 1 {
		learnRate = 1
	}
	if learnRate > 10 {
		learnRate = 10
	}
	return 0.025 + float64(learnRate-1)*0.0125
}

// effectiveOffsetCap 取 cfg.MaxLearnOffset 和 hardOffsetCap 的较小值。
func effectiveOffsetCap(cfg types.SmartControlConfig) int {
	cap := cfg.MaxLearnOffset
	if cap <= 0 || cap > hardOffsetCap {
		cap = hardOffsetCap
	}
	return cap
}

// targetTempCeiling 返回学习寻优使用的目标温度上限。
func targetTempCeiling(cfg types.SmartControlConfig) int {
	if cfg.TargetTemp > 0 {
		return cfg.TargetTemp
	}
	return defaultTargetTmp
}

// comfortBandWidth 返回目标温度下方的舒适带宽度 (°C)。
// 舒适带内不动作，避免无意义的转速抖动；带宽随滞回温差略微放宽。
func comfortBandWidth(cfg types.SmartControlConfig) int {
	band := max(cfg.Hysteresis+3, 3)
	return band
}

// localNoiseSlope 估计 rpm 附近的噪音斜率 (dB/RPM)。
// 取包含 rpm 的档案段并向两侧各扩一个点做中心差分，抑制单点测量噪声。
func localNoiseSlope(rpm int, profile []types.NoiseProfilePoint) (float64, bool) {
	n := len(profile)
	if n < 2 {
		return 0, false
	}
	seg := n - 2
	for i := 0; i < n-1; i++ {
		if rpm < profile[i+1].RPM {
			seg = i
			break
		}
	}
	lo := max(seg-1, 0)
	hi := min(seg+2, n-1)
	span := profile[hi].RPM - profile[lo].RPM
	if span <= 0 {
		return 0, false
	}
	slope := (profile[hi].DB - profile[lo].DB) / float64(span)
	if slope < 0 {
		slope = 0
	}
	return slope, true
}

// noiseDownGain 依据实测噪音档案计算降速步长增益。
//
// 思路：降速的价值 = 省下的噪音。局部噪音斜率（dB/RPM）相对全程平均斜率
// 越陡，说明在当前转速附近降一点转速就能省较多噪音，学习降速应更积极（增益>1）；
// 斜率平坦说明降速几乎听不出差别，不如保留散热余量（增益<1）。
// NoiseWeight 控制档案对学习的影响强度，0 表示完全不参考档案。
func noiseDownGain(rpm int, cfg types.SmartControlConfig) float64 {
	profile := cfg.NoiseProfile
	if len(profile) < noiseProfileMinPoints || cfg.NoiseWeight <= 0 || rpm <= 0 {
		return 1
	}
	span := profile[len(profile)-1].RPM - profile[0].RPM
	totalRise := profile[len(profile)-1].DB - profile[0].DB
	if span < noiseProfileMinSpanRPM || totalRise < noiseProfileMinRiseDB {
		return 1
	}
	avgSlope := totalRise / float64(span)
	local, ok := localNoiseSlope(rpm, profile)
	if !ok || avgSlope <= 0 {
		return 1
	}

	raw := local / avgSlope
	if raw < noiseGainRawMin {
		raw = noiseGainRawMin
	}
	if raw > noiseGainRawMax {
		raw = noiseGainRawMax
	}

	influence := float64(cfg.NoiseWeight) / noiseWeightBaseline
	if influence > 1.5 {
		influence = 1.5
	}
	gain := 1 + (raw-1)*influence
	if gain < noiseGainMin {
		gain = noiseGainMin
	}
	if gain > noiseGainMax {
		gain = noiseGainMax
	}
	return gain
}

// solveLearnStep 依据稳态温度、目标温度带与冷却效率，求出本次应施加的转速调整 (RPM)。
//
// 策略：
//   - 温度高于目标温度  → 加转速降温，步长 = α·(超出°C)/效率，确保把温度压回目标附近。
//   - 温度处于舒适带内  → 保持不动（这是消除“无脑降温”的关键：温度够低就不再加速）。
//   - 温度低于舒适带    → 主动降转速省噪音，可降幅 = α·(可上升°C)/效率；
//     冷却越低效（效率小），同样的降速带来的升温越小，于是越敢大幅降速。
//     若存在实测噪音档案，降幅再按当前转速附近的降噪收益加权（见 noiseDownGain）。
//
// 冷却效率 eff (°C/RPM) 把“温度误差”换算成“转速需求”，使步长物理合理、收敛快且不易过冲。
func solveLearnStep(steadyTemp, steadyRPM int, eff float64, haveEff bool, cfg types.SmartControlConfig) int {
	ceiling := targetTempCeiling(cfg)
	lowTarget := ceiling - comfortBandWidth(cfg)
	alpha := alphaFromLearnRate(cfg.LearnRate)

	if !haveEff || eff < effFloorPerRPM {
		eff = defaultEffPerRPM
	}
	if eff > effCeilPerRPM {
		eff = effCeilPerRPM
	}

	var step float64
	switch {
	case steadyTemp > ceiling:
		step = alpha * float64(steadyTemp-ceiling) / eff
		if step < minSafetyStep {
			step = minSafetyStep
		}
	case steadyTemp < lowTarget:
		step = -alpha * float64(lowTarget-steadyTemp) / eff * noiseDownGain(steadyRPM, cfg)
	default:
		return 0
	}

	if step > maxLearnStep {
		step = maxLearnStep
	}
	if step < -maxLearnStep {
		step = -maxLearnStep
	}

	delta := roundFloat(step)
	if steadyTemp <= ceiling && absInt(delta) < learnStepDeadRPM {
		return 0
	}
	return delta
}

// LearnSteadyOffset 根据一次稳态观测（温度 + 转速 + 冷却效率）更新学习偏移。
func LearnSteadyOffset(
	bucketIdx int,
	steadyMeanTemp int,
	steadyMeanRPM int,
	localEff float64,
	haveEff bool,
	curve []types.FanCurvePoint,
	prevOffsets []int,
	cfg types.SmartControlConfig,
) ([]int, bool) {
	if bucketIdx < 0 || bucketIdx >= len(curve) {
		return prevOffsets, false
	}

	offsets := make([]int, len(curve))
	for i := range offsets {
		if i < len(prevOffsets) {
			offsets[i] = prevOffsets[i]
		}
	}

	if steadyMeanRPM <= 0 {
		steadyMeanRPM = curve[bucketIdx].RPM + offsets[bucketIdx]
	}
	mainDelta := solveLearnStep(steadyMeanTemp, steadyMeanRPM, localEff, haveEff, cfg)
	if mainDelta == 0 {
		return offsets, false
	}

	cap := effectiveOffsetCap(cfg)
	leftMin, rightMax := GetCurveRPMBounds(curve)
	// 温度长期差一两度时，不能每轮都无条件积分直到触顶。按温差估计
	// 本次工况需要的修正余量；没有可靠效率时采用保守值。
	errorC := steadyMeanTemp - targetTempCeiling(cfg)
	if mainDelta < 0 {
		errorC += comfortBandWidth(cfg)
	}
	eff := defaultEffPerRPM
	if haveEff {
		eff = max(eff, localEff)
	}
	budget := min(cap, max(cfg.MinRPMChange, roundFloat(float64(absInt(errorC))/eff)))
	bias := types.NormalizeLearningBias(cfg.LearningBias)
	apply := func(idx, delta int) int {
		before := offsets[idx]
		lo, hi := -budget, budget
		switch bias {
		case types.LearningBiasCooling:
			lo = 0
		case types.LearningBiasQuiet:
			hi = 0
		}
		// 已有的反向偏移可能比这次的预算还大，撤销时仍遵守单步限幅。
		next := clampInt(before+delta, min(lo, before), max(hi, before))
		next = clampOffsetForPoint(next, curve[idx].RPM, leftMin, rightMax, cap)
		// 旧偏移超出当前预算时不可逆着温差修正。
		if (delta > 0 && next > before) || (delta < 0 && next < before) {
			offsets[idx] = next
		}
		return offsets[idx] - before
	}

	// 只平滑本轮增量。反复平滑存量会把刚学到的小步长抹掉，还可能把
	// 待机降速逐次扩散到高温区。中心点饱和时不再推动邻点。
	delta := mainDelta
	if bucketIdx > 0 && bucketIdx < len(curve)-1 {
		delta = roundFloat(0.75 * float64(mainDelta))
	}
	applied := apply(bucketIdx, delta)
	if applied == 0 {
		return prevOffsets, false
	}
	for _, i := range []int{bucketIdx - 1, bucketIdx + 1} {
		if i <= 0 || i >= len(curve)-1 || absInt(curve[i].Temperature-curve[bucketIdx].Temperature) > 5 {
			continue
		}
		if applied < 0 && curve[i].Temperature >= targetTempCeiling(cfg) {
			continue
		}
		apply(i, applied/4)
	}
	enforceMonotonicWithOffsets(curve, offsets, cap, leftMin, rightMax)

	changed := false
	for i := range offsets {
		if i >= len(prevOffsets) || offsets[i] != prevOffsets[i] {
			changed = true
			break
		}
	}
	return offsets, changed
}

// roundFloat 四舍五入到最近整数
func roundFloat(v float64) int {
	if v >= 0 {
		return int(v + 0.5)
	}
	return int(v - 0.5)
}

// enforceMonotonicWithOffsets 确保 (RPM_i + Δ_i) 沿 i 非递减；
// 如果某点违反，向上调整 Δ_i 直至单调（仍受 cap 与曲线 RPM 上限约束）。
func enforceMonotonicWithOffsets(curve []types.FanCurvePoint, offsets []int, cap, leftMin, rightMax int) {
	for i := 1; i < len(curve) && i < len(offsets); i++ {
		prevEffective := curve[i-1].RPM + offsets[i-1]
		currEffective := curve[i].RPM + offsets[i]
		if currEffective < prevEffective {
			needed := prevEffective - curve[i].RPM
			offsets[i] = clampOffsetForPoint(needed, curve[i].RPM, leftMin, rightMax, cap)
		}
	}
}

// ResetLearnedState 清空学习相关字段（保留可学习开关本身）。
// 旧字段也清空以保证存档一致。
func ResetLearnedState(cfg types.SmartControlConfig, curve []types.FanCurvePoint) types.SmartControlConfig {
	// rateBucketCount 来自 doc.go (rateBucketMax - rateBucketMin + 1)；
	// 这里仅为保持旧字段长度合法，不再被新算法读取。
	rateLen := rateBucketMax - rateBucketMin + 1
	cfg.LearnedOffsets = make([]int, len(curve))
	cfg.LearnedOffsetsHeat = make([]int, len(curve))
	cfg.LearnedOffsetsCool = make([]int, len(curve))
	cfg.LearnedRateHeat = make([]int, rateLen)
	cfg.LearnedRateCool = make([]int, rateLen)
	return cfg
}
