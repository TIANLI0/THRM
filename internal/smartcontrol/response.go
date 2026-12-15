package smartcontrol

import (
	"math"
	"time"

	"github.com/TIANLI0/THRM/internal/types"
)

// ThermalResponse 只用于学习开启时的实时控温。用一阶热响应近似机身积热，
// 不把芯片的瞬时温度当成整个散热系统已经达到的温度。
type ThermalResponse struct {
	last        time.Time
	temp, power float64
	output      int
}

// Filter 以实际秒数计算平滑系数。负载上升且温度也在上升时缩短响应时间；
// 功耗缺失时只用温度。降温时保留一段风量，让机身余热有时间释放。
func (r *ThermalResponse) Filter(now time.Time, filtered int, data types.TemperatureData, cfg types.SmartControlConfig) int {
	dt := now.Sub(r.last)
	power := data.CPUPower + data.GPUPower
	if dt <= 0 || dt > maxSampleGap || r.last.IsZero() {
		*r = ThermalResponse{last: now, temp: float64(filtered), output: filtered, power: power}
	} else {
		// 目标附近 1~2 度的往返波动使用对称响应，防止仅因升快降慢
		// 就把稳定温度越估越高。
		delta := float64(filtered) - r.temp
		tau := 10.0
		switch {
		case delta < -2:
			tau = 14
		case delta > 0 && (filtered >= targetTempCeiling(cfg)+5 || (r.power > 0 && power-r.power > max(12, r.power*0.2))):
			tau = 2
		case delta > 2:
			tau = 4
		}
		r.temp += delta * -math.Expm1(-dt.Seconds()/tau)
		r.power += (power - r.power) * -math.Expm1(-dt.Seconds()/15)
		r.last = now
		// 在相邻整数温度之间留一点回差，稳定相差一度时仍会跟上。
		if math.Abs(r.temp-float64(r.output)) >= min(0.95, 0.5+0.2*float64(cfg.Hysteresis)) {
			r.output = roundFloat(r.temp)
		}
	}
	// 高温不能被单点过滤、用户的长采样窗口或热惯性掩盖。只让本次查曲线
	// 快速响应，避免一次尖峰让随后的几十秒都维持高转。
	if data.ControlTemp >= min(85, targetTempCeiling(cfg)+10) {
		return max(r.output, data.ControlTemp)
	}
	return r.output
}
