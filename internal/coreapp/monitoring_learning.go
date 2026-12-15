package coreapp

import (
	"slices"
	"time"

	"github.com/TIANLI0/THRM/internal/smartcontrol"
	"github.com/TIANLI0/THRM/internal/types"
)

// 每次连续的自动控温会话独享短期热状态。仅曲线偏移按方案持久化。
type learningSession struct {
	response    smartcontrol.ThermalResponse
	observer    *smartcontrol.StableObserver
	lastFan     *types.FanData
	lastUpdate  int64
	lastTick    time.Time
	source, gpu string
}

func (s *temperatureMonitorState) resetThermalHistory() {
	s.learning = nil
	s.rawTempHistory = s.rawTempHistory[:0]
	s.recentAvgTemps = s.recentAvgTemps[:0]
	s.recentControlTemps = s.recentControlTemps[:0]
	s.tempEMAReady = false
}

// 不用整份配置的修订号作失效条件。无关的设置和学习自身保存的结果
// 不应打断采样，同一条曲线下用户重置偏移则必须生效。
func sameLearningContext(a, b *types.AppConfig) bool {
	x, y := &a.SmartControl, &b.SmartControl
	return a.AutoControl == b.AutoControl && x.Learning == y.Learning &&
		a.ActiveFanCurveProfileID == b.ActiveFanCurveProfileID && slices.Equal(a.FanCurve, b.FanCurve) &&
		a.TempSource == b.TempSource && a.CpuSensor == b.CpuSensor && slices.Equal(a.CpuSensors, b.CpuSensors) &&
		a.GpuSensor == b.GpuSensor && a.GpuDevice == b.GpuDevice && a.DisableGpuMonitoring == b.DisableGpuMonitoring &&
		a.TempSampleCount == b.TempSampleCount && a.TempUpdateRate == b.TempUpdateRate &&
		x.TargetTemp == y.TargetTemp && x.LearningBias == y.LearningBias && x.FilterTransientSpike == y.FilterTransientSpike &&
		x.LearnWindow == y.LearnWindow && x.LearnDelay == y.LearnDelay && x.MaxLearnOffset == y.MaxLearnOffset &&
		slices.Equal(x.LearnedOffsets, y.LearnedOffsets)
}

func (s *temperatureMonitorState) prepareLearning(now time.Time, temp types.TemperatureData) {
	// 指定传感器丢失时，读温层仍可用另一颗芯片维持控温。不能把
	// 回退前后的热响应、平衡点拼在一起。
	source := temp.ControlSource
	switch {
	case temp.CPUTemp > 0 && temp.GPUTemp <= 0:
		source = types.TempSourceCPU
	case temp.GPUTemp > 0 && temp.CPUTemp <= 0:
		source = types.TempSourceGPU
	}
	l := s.learning
	if l == nil || l.source != source || l.gpu != temp.SelectedGpuDevice ||
		!now.After(l.lastTick) || now.Sub(l.lastTick) > max(3*s.updateInterval, 8*time.Second) {
		s.resetThermalHistory()
		s.learning = &learningSession{
			observer: smartcontrol.NewStableObserver(len(s.cfg.FanCurve)),
			source:   source,
			gpu:      temp.SelectedGpuDevice,
		}
	}
	s.learning.lastTick = now
}

func (a *CoreApp) monitorLearnSteadyOffset(s *temperatureMonitorState, now time.Time, temp types.TemperatureData, fan *types.FanData, prevTargetRPM int, spike bool) {
	l := s.learning
	// HID/BLE 每帧发布一个新快照。指针未变是同一帧，数值相同的新帧则是
	// 合法的稳态。风扇读数采于下发前，不把调速前的读数配给新指令。
	fresh := fan != nil && fan != l.lastFan && temp.UpdateTime > l.lastUpdate
	l.lastFan, l.lastUpdate = fan, temp.UpdateTime
	selected := types.NormalizeTempSource(s.cfg.TempSource)
	fallback := selected != types.TempSourceMax && selected != l.source
	if !fresh || !temp.BridgeOk || fallback || spike || s.lastTargetRPM <= 0 || prevTargetRPM != s.lastTargetRPM ||
		fan.TargetRPM == 0 || absRPMDelta(int(fan.TargetRPM), prevTargetRPM) > 150 {
		l.observer.Reset()
		return
	}
	steady := l.observer.Observe(smartcontrol.ThermalSample{
		At: now, Temp: temp.ControlTemp, RPM: int(fan.CurrentRPM), TargetRPM: prevTargetRPM,
		CPUPower: temp.CPUPower, GPUPower: temp.GPUPower,
		CPUFanRPM: temp.CPUFanRPM, GPUFanRPM: temp.GPUFanRPM,
	}, s.cfg.FanCurve, s.smartCfg)
	if !steady.Ready {
		return
	}
	offsets, changed := smartcontrol.LearnSteadyOffset(steady.BucketIdx, steady.MeanTemp, steady.MeanRPM,
		steady.LocalEff, steady.HaveEff, s.cfg.FanCurve, s.smartCfg.LearnedOffsets, s.smartCfg)
	if !changed {
		return
	}
	// 在设置更新、方案切换和手动重置之间原子合并，拒绝过期的观测结果。
	a.mutex.Lock()
	_, merged := a.configManager.Mutate(func(cur *types.AppConfig) bool {
		if !sameLearningContext(&s.cfg, cur) {
			return false
		}
		cur.SmartControl.LearnedOffsets = cloneIntSlice(offsets)
		storeSmartControlOffsetsForActiveProfile(cur)
		return true
	})
	a.mutex.Unlock()
	if merged {
		s.smartCfg.LearnedOffsets = offsets
		s.cfg.SmartControl = s.smartCfg
		a.learnedOffsetsUnsaved.Store(true)
		s.learningUnbroadcast = true
	}
}
