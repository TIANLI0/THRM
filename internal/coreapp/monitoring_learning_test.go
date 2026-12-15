package coreapp

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/TIANLI0/THRM/internal/ipc"
	"github.com/TIANLI0/THRM/internal/types"
)

func newLearningTestState(t *testing.T) (*CoreApp, *temperatureMonitorState) {
	t.Helper()
	app := newConfigTestApp(t)
	app.configManager.Mutate(func(c *types.AppConfig) bool {
		c.AutoControl = true
		storeSmartControlOffsetsForActiveProfile(c)
		return true
	})
	cfg, rev := app.configManager.GetWithRevision()
	return app, &temperatureMonitorState{
		cfg: cfg, cfgRevision: rev, cachedCfg: cfg, cachedCfgRevision: rev,
		smartCfg: cfg.SmartControl, smartCfgRevision: rev,
		updateInterval: 2 * time.Second, lastTargetRPM: 2000,
	}
}

func TestLearningRequiresFreshFeedback(t *testing.T) {
	for _, reason := range []string{"missing fan", "cached fan", "stopped", "stale sensor", "bridge fallback", "spike", "wrong target", "write failed"} {
		t.Run(reason, func(t *testing.T) {
			app, s := newLearningTestState(t)
			t0 := time.Unix(1000, 0)
			for i := range 30 {
				now := t0.Add(time.Duration(i) * s.updateInterval)
				temp := types.TemperatureData{ControlTemp: 55, BridgeOk: true, UpdateTime: now.UnixMilli()}
				fan := &types.FanData{CurrentRPM: 2000, TargetRPM: 2000}
				s.prepareLearning(now, temp)
				if i == 15 {
					switch reason {
					case "missing fan":
						fan = nil
					case "cached fan":
						fan = s.learning.lastFan
					case "stopped":
						fan.CurrentRPM = 0
					case "stale sensor":
						temp.UpdateTime = s.learning.lastUpdate
					case "bridge fallback":
						temp.BridgeOk = false
					case "wrong target":
						fan.TargetRPM = 2600
					case "write failed":
						s.lastTargetRPM = -1
					}
				}
				app.monitorLearnSteadyOffset(s, now, temp, fan, 2000, i == 15 && reason == "spike")
				s.lastTargetRPM = 2000
			}
			if app.learnedOffsetsUnsaved.Load() {
				t.Fatal("joined two partial windows across invalid feedback")
			}
		})
	}
}

func TestLearningContextAndReset(t *testing.T) {
	app, s := newLearningTestState(t)
	observe := func(i int) {
		now := time.Unix(1000+int64(2*i), 0)
		temp := types.TemperatureData{ControlTemp: 55, BridgeOk: true, UpdateTime: now.UnixMilli()}
		s.prepareLearning(now, temp)
		app.monitorLearnSteadyOffset(s, now, temp, &types.FanData{CurrentRPM: 2000, TargetRPM: 2000}, 2000, false)
	}
	for i := range 19 {
		observe(i)
	}
	if !app.learnedOffsetsUnsaved.Load() || s.smartCfg.LearnedOffsets[5] >= 0 {
		t.Fatalf("expected quiet correction without optional sensors: %v", s.smartCfg.LearnedOffsets)
	}
	session := s.learning
	app.monitorRefreshConfig(s, time.Unix(1038, 0))
	app.monitorNormalizeSmartConfig(s)
	if s.learning != session {
		t.Fatal("saving offsets discarded the current session")
	}
	for i := 19; i < 37; i++ {
		observe(i)
	}
	// 模拟周期读完配置、写入偏移前恰好收到了用户重置。
	if err := app.ResetLearnedOffsets(); err != nil {
		t.Fatal(err)
	}
	observe(37)
	if offsets := app.configManager.Get().SmartControl.LearnedOffsets; !slices.Equal(offsets, make([]int, len(offsets))) {
		t.Fatalf("stale observation undid reset: %v", offsets)
	}
	app.monitorRefreshConfig(s, time.Unix(1076, 0))
	if s.learning != nil {
		t.Fatal("reset did not discard pending state")
	}
}

func TestLearningDoesNotTrainOnBackupSensor(t *testing.T) {
	app, s := newLearningTestState(t)
	cfg, _ := app.configManager.Mutate(func(c *types.AppConfig) bool {
		c.TempSource = types.TempSourceGPU
		return true
	})
	s.cfg = cfg
	t0 := time.Unix(1000, 0)
	for i := range 24 {
		now := t0.Add(time.Duration(i) * s.updateInterval)
		d := types.TemperatureData{ControlSource: types.TempSourceGPU, ControlTemp: 55, CPUTemp: 55, BridgeOk: true, UpdateTime: now.UnixMilli()}
		_, control, spike := s.controlTemperature(now, d)
		if control != 55 {
			t.Fatalf("backup temperature not used for control: %d", control)
		}
		app.monitorLearnSteadyOffset(s, now, d, &types.FanData{CurrentRPM: 2000, TargetRPM: 2000}, 2000, spike)
	}
	if app.learnedOffsetsUnsaved.Load() {
		t.Fatal("GPU curve learned from CPU fallback")
	}
	_, control, _ := s.controlTemperature(t0.Add(48*time.Second), types.TemperatureData{
		ControlSource: types.TempSourceGPU, ControlTemp: 71, CPUTemp: 55, GPUTemp: 71,
	})
	if control != 71 {
		t.Fatalf("reused fallback sensor history after recovery: %d", control)
	}
}

func TestLearningContextInvalidatedOnlyByRelevantChanges(t *testing.T) {
	base := types.GetDefaultConfig(false)
	for name, edit := range map[string]func(*types.AppConfig){
		"auto off":         func(c *types.AppConfig) { c.AutoControl = !c.AutoControl },
		"learning off":     func(c *types.AppConfig) { c.SmartControl.Learning = false },
		"new profile":      func(c *types.AppConfig) { c.ActiveFanCurveProfileID = "different" },
		"same length edit": func(c *types.AppConfig) { c.FanCurve[3].RPM += 50 },
		"sensor selection": func(c *types.AppConfig) { c.CpuSensors = []string{"cpu/package"} },
		"target":           func(c *types.AppConfig) { c.SmartControl.TargetTemp++ },
		"bias":             func(c *types.AppConfig) { c.SmartControl.LearningBias = types.LearningBiasQuiet },
		"unrelated":        func(c *types.AppConfig) { c.Brightness++ },
	} {
		next := base.Clone()
		edit(&next)
		if sameLearningContext(&base, &next) != (name == "unrelated") {
			t.Errorf("wrong context decision for %s", name)
		}
	}
}

func TestLearningSeparatesProfilesAndPreservesUneditedPoints(t *testing.T) {
	app, _ := newLearningTestState(t)
	cfg, _ := app.configManager.Mutate(func(c *types.AppConfig) bool {
		c.SmartControl.LearnedOffsets[4] = -80
		c.SmartControl.LearnedOffsets[5] = -70
		storeSmartControlOffsetsForActiveProfile(c)
		return true
	})
	_, err := app.SaveFanCurveProfile(ipc.SaveFanCurveProfileParams{Name: "New", Curve: cfg.FanCurve, SetActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if offsets := app.configManager.Get().SmartControl.LearnedOffsets; !slices.Equal(offsets, make([]int, len(offsets))) {
		t.Fatalf("new profile inherited another curve's offsets: %v", offsets)
	}
	if _, err := app.SetActiveFanCurveProfile(cfg.ActiveFanCurveProfileID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.SmartControl.LearnedOffsets, app.configManager.Get().SmartControl.LearnedOffsets) {
		t.Fatal("profile lost its offsets")
	}
	edited := slices.Delete(slices.Clone(cfg.FanCurve), 1, 2)
	edited[3].RPM += 50
	if err := app.SetFanCurve(edited); err != nil {
		t.Fatal(err)
	}
	if got := app.configManager.Get().SmartControl.LearnedOffsets; got[3] != 0 || got[4] != -70 || got[5] != 0 {
		t.Fatalf("offsets not matched to unchanged points: %v", got)
	}
}

func TestThermalControlIgnoresJitterButRespondsToHeat(t *testing.T) {
	_, s := newLearningTestState(t)
	now := time.Unix(1000, 0)
	step := func(temp int) int {
		now = now.Add(s.updateInterval)
		_, control, _ := s.controlTemperature(now, types.TemperatureData{ControlTemp: temp})
		return control
	}
	for i := range 60 {
		if got := step(68 + i%2); got != 68 {
			t.Fatalf("followed a 1°C oscillation at %d: %d", i, got)
		}
	}
	if got := step(75); got != 68 {
		t.Fatalf("isolated spike changed output to %d", got)
	}
	for range 5 {
		step(75)
	}
	if got := step(75); got < 74 {
		t.Fatalf("too slow on sustained heat: %d", got)
	}
	for range 3 {
		step(55)
	}
	if got := step(55); got <= 60 {
		t.Fatalf("dropped immediately despite residual heat: %d", got)
	}
	s.cfg.TempSampleCount = 20
	for range 8 {
		step(55)
	}
	if got := step(92); got != 92 {
		t.Fatalf("overheat masked by smoothing: %d", got)
	}
	now = now.Add(time.Hour)
	if got := step(46); got != 46 {
		t.Fatalf("reused state after sleep: %d", got)
	}
	s.smartCfg.Learning = false
	s.cfg.TempSampleCount = 1
	if got := step(48); got != 48 {
		t.Fatalf("thermal filter active with learning off: %d", got)
	}
}

// 合成闭环：电机先跟踪指令，机身经过数十秒才接近新的平衡温度。
// 加入整数温度和 100 RPM 量化，验证在没有校准数据时能自行学习并收敛。
func TestLearningWithDelayedExternalCooling(t *testing.T) {
	app, s := newLearningTestState(t)
	temperature, rpm := 55.0, 2000.0
	for i := range 1200 {
		now := time.Unix(1000+int64(2*i), 0)
		app.monitorRefreshConfig(s, now)
		app.monitorNormalizeSmartConfig(s)
		power, equilibrium := 25.0, 55.0
		if i >= 400 && i < 800 {
			power, equilibrium = 105, 76
		}
		rpm += (float64(s.lastTargetRPM) - rpm) * (1 - math.Exp(-2.0/3))
		temperature += (equilibrium - 0.004*(rpm-2000) - temperature) * (1 - math.Exp(-2.0/40))
		d := types.TemperatureData{ControlTemp: int(math.Round(temperature)), CPUPower: power, BridgeOk: true, UpdateTime: now.UnixMilli()}
		fan := &types.FanData{CurrentRPM: uint16(math.Round(rpm/100) * 100), TargetRPM: uint16(s.lastTargetRPM)}
		prev := s.lastTargetRPM
		_, control, spike := s.controlTemperature(now, d)
		_, target := monitorComputeTargetRPM(control, s.cfg.FanCurve, s.smartCfg, prev)
		if shouldSendTargetRPM(target, prev, s.smartCfg.MinRPMChange, fan) {
			s.lastTargetRPM = target
		}
		app.monitorLearnSteadyOffset(s, now, d, fan, prev, spike)
		if target-prev > s.smartCfg.RampUpLimit || prev-target > s.smartCfg.RampDownLimit || target < 1000 || target > 4000 {
			t.Fatalf("step %d: invalid RPM change %d to %d", i, prev, target)
		}
		if (i == 399 || i == 1199) && (target >= 2000 || s.smartCfg.LearnedOffsets[5] >= 0) {
			t.Fatalf("idle did not quiet down: %d %v", target, s.smartCfg.LearnedOffsets)
		}
		if i == 799 && (target <= 2900 || s.smartCfg.LearnedOffsets[8] <= 0) {
			t.Fatalf("sustained heat did not increase cooling: %d %v", target, s.smartCfg.LearnedOffsets)
		}
	}
}
