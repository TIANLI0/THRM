package smartcontrol

import (
	"slices"
	"testing"
	"time"

	"github.com/TIANLI0/THRM/internal/types"
)

func TestObserverRequiresRealTimeAndContinuousSamples(t *testing.T) {
	curve := types.GetDefaultFanCurve()
	cfg := types.GetDefaultSmartControlConfig(curve)
	cfg.LearnWindow, cfg.LearnDelay = 3, 1
	start := time.Unix(1000, 0)
	for _, interval := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} {
		o := NewStableObserver(len(curve))
		for dt := time.Duration(0); dt <= settleDuration+stableDuration; dt += interval {
			// 跨 60/65°C 桶的分界小幅波动，不要求能读到功耗或内置风扇。
			x := ThermalSample{At: start.Add(dt), Temp: 62 + int(dt/interval)%2, RPM: 2500, TargetRPM: 2500}
			r := o.Observe(x, curve, cfg)
			if r.Ready != (dt == settleDuration+stableDuration) || r.HaveEff {
				t.Fatalf("period %s at %s, result %+v", interval, dt, r)
			}
		}
	}
}

func TestObserverRejectsInterruptedOrDriftingWindows(t *testing.T) {
	curve := types.GetDefaultFanCurve()
	cfg := types.GetDefaultSmartControlConfig(curve)
	const period = 2 * time.Second
	for name, disturb := range map[string]func(*ThermalSample, int){
		"empty tachometer": func(s *ThermalSample, i int) {
			if i == 12 {
				s.RPM = 0
			}
		},
		"unreachable speed": func(s *ThermalSample, i int) { s.RPM -= 200 },
		"speed change": func(s *ThermalSample, i int) {
			if i == 12 {
				s.TargetRPM += 300
				s.RPM += 300
			}
		},
		"other bucket": func(s *ThermalSample, i int) {
			if i == 12 {
				s.Temp += 12
			}
		},
		"suspend": func(s *ThermalSample, i int) {
			if i >= 12 {
				s.At = s.At.Add(time.Hour)
			}
		},
		"duplicate timestamp": func(s *ThermalSample, i int) {
			if i == 12 {
				s.At = s.At.Add(-period)
			}
		},
		"load moves to GPU": func(s *ThermalSample, i int) {
			if i >= 12 {
				s.CPUPower -= 25
				s.GPUPower += 25
			}
		},
		"built-in fan change": func(s *ThermalSample, i int) {
			if i >= 12 {
				s.CPUFanRPM += 850
			}
		},
		"power signal lost": func(s *ThermalSample, i int) {
			if i >= 12 {
				s.GPUPower = 0
			}
		},
		"heat soak":        func(s *ThermalSample, i int) { s.Temp += i / 8 },
		"residual cooling": func(s *ThermalSample, i int) { s.Temp -= i / 8 },
	} {
		t.Run(name, func(t *testing.T) {
			o := NewStableObserver(len(curve))
			for i := 0; i <= 19; i++ {
				x := ThermalSample{At: time.Unix(1000, 0).Add(time.Duration(i) * period), Temp: 70, RPM: 3000, TargetRPM: 3000, CPUPower: 50, GPUPower: 80, CPUFanRPM: 2500}
				disturb(&x, i)
				if r := o.Observe(x, curve, cfg); r.Ready {
					t.Fatalf("learned from transient at %d: %+v", i, r)
				}
			}
		})
	}
}

func TestEfficiencyRequiresComparableLoadsAndMeasurableCooling(t *testing.T) {
	first := ThermalSample{At: time.Unix(100, 0), RPM: 2000, Temp: 70, CPUPower: 40, GPUPower: 80, GPUFanRPM: 2400}
	for name, edit := range map[string]func(*ThermalSample){
		"unchanged load":      func(s *ThermalSample) {},
		"load redistribution": func(s *ThermalSample) { s.CPUPower += 15; s.GPUPower -= 15 },
		"internal fan":        func(s *ThermalSample) { s.GPUFanRPM += 500 },
		"expired":             func(s *ThermalSample) { s.At = s.At.Add(equilibriumLifetime) },
		"no effect":           func(s *ThermalSample) { s.Temp = 70 },
		"wrong direction":     func(s *ThermalSample) { s.Temp = 71 },
		"one tachometer step": func(s *ThermalSample) { s.RPM = 2100 },
	} {
		t.Run(name, func(t *testing.T) {
			o := NewStableObserver(1)
			o.recordEquilibrium(0, first)
			next := first
			next.At = first.At.Add(time.Minute)
			next.RPM += 400
			next.Temp -= 2
			edit(&next)
			o.recordEquilibrium(0, next)
			if eff, ok := o.localEfficiency(0); ok != (name == "unchanged load") || ok && eff != 0.005 {
				t.Fatalf("efficiency=%g ok=%v history=%+v", eff, ok, o.history)
			}
		})
	}
}

func TestLearnedCurvePreservesStopLowSpeedAndHotRegion(t *testing.T) {
	curve := []types.FanCurvePoint{{Temperature: 30, RPM: 0}, {Temperature: 40, RPM: 800}, {Temperature: 50, RPM: 1100}, {Temperature: 60, RPM: 1800}, {Temperature: 70, RPM: 2400}, {Temperature: 80, RPM: 3500}}
	cfg := types.GetDefaultSmartControlConfig(curve)
	cfg.LearnedOffsets = []int{200, -300, -300, -300, -300, -300}
	for temp, want := range map[int]int{30: 0, 40: 800, 50: 1000, 60: 1500, 65: 1920, 68: 2280, 70: 2400, 80: 3500} {
		if got := CalculateTargetRPM(temp, curve, cfg); got != want {
			t.Errorf("%d°C: got %d RPM, want %d", temp, got, want)
		}
	}
	for temp := 30; temp <= 90; temp++ {
		if CalculateTargetRPM(temp, curve, cfg) < CalculateTargetRPM(temp-1, curve, cfg) {
			t.Fatalf("speed falls on heating at %d°C", temp)
		}
	}
	ramp := []types.FanCurvePoint{{Temperature: 30, RPM: 0}, {Temperature: 50, RPM: 2000}}
	cfg.LearnedOffsets = []int{0, -300}
	for temp, want := range map[int]int{30: 0, 38: 800, 40: 1000, 41: 1000, 50: 1700} {
		if got := CalculateTargetRPM(temp, ramp, cfg); got != want {
			t.Errorf("stop ramp at %d°C: got %d RPM, want %d", temp, got, want)
		}
	}
}

func TestLearningStopsAtLocalLimitWithoutMovingOtherPoints(t *testing.T) {
	curve := types.GetDefaultFanCurve()
	cfg := types.GetDefaultSmartControlConfig(curve)
	original := slices.Clone(curve)
	idx := pickBucketIndex(69, curve)
	for range 100 {
		cfg.LearnedOffsets, _ = LearnSteadyOffset(idx, 69, 3000, 0, false, curve, cfg.LearnedOffsets, cfg)
	}
	if got := cfg.LearnedOffsets[idx]; got < cfg.MinRPMChange || got >= cfg.MaxLearnOffset {
		t.Fatalf("small persistent error should settle before saturation: %v", cfg.LearnedOffsets)
	}
	prev := slices.Clone(cfg.LearnedOffsets)
	next, changed := LearnSteadyOffset(idx, 69, 3000, 0, false, curve, cfg.LearnedOffsets, cfg)
	if changed || !slices.Equal(prev, next) || !slices.Equal(curve, original) {
		t.Fatalf("did not settle: %v -> %v, changed=%v", prev, next, changed)
	}
}
