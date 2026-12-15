package smartcontrol

import (
	"math"
	"time"

	"github.com/TIANLI0/THRM/internal/types"
)

// 外置风扇到速与机身热稳定是两件事。这些是最短观察时间，之后仍要检查
// 温度漂移。LearnDelay / LearnWindow 继续约束最少的独立读数。
const (
	settleDuration      = 12 * time.Second
	stableDuration      = 24 * time.Second
	maxSampleGap        = 15 * time.Second
	equilibriumLifetime = 15 * time.Minute
	// 实际转速可能按 100 RPM 量化。单次允许两个台阶，整段平均更严格。
	rpmTolerance = 200
)

// ThermalSample 保存同一时刻的原始读数。TargetRPM 是已下发的目标，不能代替 RPM。
type ThermalSample struct {
	At                   time.Time
	Temp, RPM, TargetRPM int
	CPUPower, GPUPower   float64
	CPUFanRPM, GPUFanRPM int
}

// SteadyResult 是一次稳态观测的结果。
type SteadyResult struct {
	BucketIdx int     // 命中的曲线点索引；-1 表示无效
	MeanTemp  int     // 稳态平均温度 (°C)
	MeanRPM   int     // 稳态期间的平均实测转速 (RPM)
	LocalEff  float64 // 局部冷却效率 (°C/RPM)，正值
	HaveEff   bool    // 是否成功估计出冷却效率
	Ready     bool    // 是否达到稳态、可触发一次学习
}

// StableObserver 先判稳再按平均温度归桶。整台机器只保留一个连续窗口，
// 既允许量化温度在两个桶之间波动，又不会把分离的两次访问拼起来。
type StableObserver struct {
	start   ThermalSample
	last    time.Time
	delay   int
	samples []ThermalSample
	history [][]ThermalSample
}

func NewStableObserver(curveLen int) *StableObserver {
	return &StableObserver{
		samples: make([]ThermalSample, 0, 32),
		history: make([][]ThermalSample, max(curveLen, 1)),
	}
}

// Reset 中断本次观测。切换设备、温度来源或曲线时，调用方重建整个观察者。
func (o *StableObserver) Reset() {
	o.start = ThermalSample{}
	o.last = time.Time{}
	o.delay = 0
	o.samples = o.samples[:0]
}

// CPU/GPU 分开比较，避免总功耗不变时误判负载转移。两次都没有该传感器
// 则跳过这一项，读数中途出现或消失则重新观察。
func (a ThermalSample) similarLoad(b ThermalSample, tolerance float64) bool {
	closeEnough := func(x, y, floor, ratio float64) bool {
		if x == 0 || y == 0 {
			return x == y
		}
		return math.Abs(x-y) <= tolerance*max(floor, min(x, y)*ratio)
	}
	return closeEnough(a.CPUPower, b.CPUPower, 6, 0.12) &&
		closeEnough(a.GPUPower, b.GPUPower, 6, 0.12) &&
		closeEnough(float64(a.CPUFanRPM), float64(b.CPUFanRPM), 200, 0.08) &&
		closeEnough(float64(a.GPUFanRPM), float64(b.GPUFanRPM), 200, 0.08)
}

// Observe 使用原始温度而非已经平滑的控温值。负载突变或明显调速后，
// 重新等待机身和散热器平衡，不能沿用上个工况剩余的采样。
func (o *StableObserver) Observe(s ThermalSample, curve []types.FanCurvePoint, cfg types.SmartControlConfig) SteadyResult {
	pending := SteadyResult{BucketIdx: -1}
	if s.At.IsZero() || s.Temp <= 0 || s.RPM <= 0 || s.TargetRPM <= 0 ||
		absInt(s.RPM-s.TargetRPM) > rpmTolerance || len(curve) == 0 {
		o.Reset()
		return pending
	}
	if len(o.history) != len(curve) {
		*o = *NewStableObserver(len(curve))
	}
	if !s.At.After(o.last) || s.At.Sub(o.last) > maxSampleGap ||
		absInt(s.TargetRPM-o.start.TargetRPM) > 120 ||
		absInt(s.Temp-o.start.Temp) > 4 || !s.similarLoad(o.start, 2.5) {
		o.Reset()
	}
	if o.start.At.IsZero() {
		o.start = s
	}
	o.last = s.At
	if s.At.Sub(o.start.At) < settleDuration || o.delay < clampInt(cfg.LearnDelay, 0, 8) {
		o.delay++
		return pending
	}
	window := clampInt(cfg.LearnWindow, 3, 24)
	o.samples = append(o.samples, s)
	// 采样周期至少一秒。保留满足时长和点数的最短尾段，让小扰动自行滑出。
	for len(o.samples) > window && s.At.Sub(o.samples[1].At) >= stableDuration {
		o.samples = o.samples[1:]
	}
	if len(o.samples) < window || s.At.Sub(o.samples[0].At) < stableDuration {
		return pending
	}
	mean, ok := steadyMean(o.samples)
	if !ok {
		return pending
	}
	o.Reset()
	idx := pickBucketIndex(mean.Temp, curve)
	o.recordEquilibrium(idx, mean)
	eff, haveEff := o.localEfficiency(idx)
	return SteadyResult{BucketIdx: idx, MeanTemp: mean.Temp, MeanRPM: mean.RPM, LocalEff: eff, HaveEff: haveEff, Ready: true}
}

func sampleMean(samples []ThermalSample) (ThermalSample, float64) {
	var sum ThermalSample
	for _, p := range samples {
		sum.Temp += p.Temp
		sum.RPM += p.RPM
		sum.TargetRPM += p.TargetRPM
		sum.CPUPower += p.CPUPower
		sum.GPUPower += p.GPUPower
		sum.CPUFanRPM += p.CPUFanRPM
		sum.GPUFanRPM += p.GPUFanRPM
	}
	n := len(samples)
	t := float64(sum.Temp) / float64(n)
	sum.Temp = roundFloat(t)
	sum.RPM /= n
	sum.TargetRPM /= n
	sum.CPUPower /= float64(n)
	sum.GPUPower /= float64(n)
	sum.CPUFanRPM /= n
	sum.GPUFanRPM /= n
	sum.At = samples[n-1].At
	return sum, t
}

func steadyMean(samples []ThermalSample) (ThermalSample, bool) {
	loT, hiT := samples[0].Temp, samples[0].Temp
	loR, hiR := samples[0].RPM, samples[0].RPM
	for _, p := range samples {
		loT, hiT = min(loT, p.Temp), max(hiT, p.Temp)
		loR, hiR = min(loR, p.RPM), max(hiR, p.RPM)
	}
	// 只看极差会把缓慢升温或降温学成平衡点。前后半段保留小数，
	// 避免整数温度量化掩盖漂移。
	n := len(samples) / 2
	first, t1 := sampleMean(samples[:n])
	last, t2 := sampleMean(samples[len(samples)-n:])
	if hiT-loT > 3 || hiR-loR > 300 || math.Abs(t2-t1) >= 0.8 ||
		absInt(last.RPM-first.RPM) > 100 || !first.similarLoad(last, 1) {
		return ThermalSample{}, false
	}
	mean, _ := sampleMean(samples)
	return mean, absInt(mean.RPM-mean.TargetRPM) <= 120
}

// 没有功耗时仍按温差小步学习，但不从两个未知负载反推每转的降温幅度。
// 低负载门槛与散热收益分析一致。
func (o *StableObserver) recordEquilibrium(idx int, s ThermalSample) {
	hist := o.history[idx]
	kept := hist[:0]
	if s.CPUPower+s.GPUPower >= 15 {
		for _, p := range hist {
			age := s.At.Sub(p.At)
			if age >= 0 && age <= equilibriumLifetime && s.similarLoad(p, 1) &&
				absInt(p.RPM-s.RPM) >= 80 && !staleEquilibrium(p, s.RPM, s.Temp) {
				kept = append(kept, p)
			}
		}
		kept = append(kept, s)
		if len(kept) > effHistoryLen {
			kept = kept[1:]
		}
	}
	o.history[idx] = kept
}

// pickBucketIndex 按最近邻选择温度所属的曲线点。
func pickBucketIndex(temp int, curve []types.FanCurvePoint) int {
	if len(curve) == 0 {
		return -1
	}
	if temp <= curve[0].Temperature {
		return 0
	}
	if temp >= curve[len(curve)-1].Temperature {
		return len(curve) - 1
	}
	for i := 0; i < len(curve)-1; i++ {
		if temp >= curve[i].Temperature && temp < curve[i+1].Temperature {
			if temp-curve[i].Temperature < curve[i+1].Temperature-temp {
				return i
			}
			return i + 1
		}
	}
	return len(curve) - 1
}

// staleEquilibrium 判断旧平衡点 p 是否与新平衡点 (rpm, temp) 热学矛盾，
// 即来自不同的环境/负载工况：
//   - 方向矛盾：低转速点反而更冷（或高转速点反而更热），超出 eqConsistencyBand；
//   - 幅度矛盾：两点隐含的冷却效率超过物理上限 effCeilPerRPM。
func staleEquilibrium(p ThermalSample, rpm, temp int) bool {
	if p.RPM < rpm {
		if p.Temp+eqConsistencyBand < temp {
			return true
		}
		maxDrop := effCeilPerRPM*float64(rpm-p.RPM) + eqConsistencyBand
		return float64(p.Temp-temp) > maxDrop
	}
	if p.RPM > rpm {
		if p.Temp > temp+eqConsistencyBand {
			return true
		}
		maxDrop := effCeilPerRPM*float64(p.RPM-rpm) + eqConsistencyBand
		return float64(temp-p.Temp) > maxDrop
	}
	return false
}

// localEfficiency 对桶历史中的全部平衡点做最小二乘回归，估计局部冷却效率
// (°C/RPM, 正值)。相比只取两个端点，回归对单点测量噪声更稳健。
// 更高转速对应更低温度时效率为正；若数据不足或冷却无效则保守处理。
func (o *StableObserver) localEfficiency(idx int) (float64, bool) {
	if idx < 0 || idx >= len(o.history) {
		return 0, false
	}
	hist := o.history[idx]
	if len(hist) < 2 {
		return 0, false
	}
	minRPM, maxRPM := hist[0].RPM, hist[0].RPM
	sumR, sumT := 0, 0
	for _, p := range hist {
		if p.RPM < minRPM {
			minRPM = p.RPM
		}
		if p.RPM > maxRPM {
			maxRPM = p.RPM
		}
		sumR += p.RPM
		sumT += p.Temp
	}
	if maxRPM-minRPM < minRPMSpanForEff {
		return 0, false
	}
	meanR := float64(sumR) / float64(len(hist))
	meanT := float64(sumT) / float64(len(hist))
	var cov, varR float64
	for _, p := range hist {
		dr := float64(p.RPM) - meanR
		cov += dr * (float64(p.Temp) - meanT)
		varR += dr * dr
	}
	// 冷却有效时温度随转速下降，回归斜率为负，取反得到正效率。
	eff := -cov / varR
	// 温度不降可能是处理器自动提高了功耗，也可能是量化误差。
	// 不能把它当成低效率的证据，进而激进地降速。
	if eff < effFloorPerRPM || eff > effCeilPerRPM {
		return 0, false
	}
	return eff, true
}
