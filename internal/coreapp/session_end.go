package coreapp

import (
	"errors"
	"fmt"
	"time"

	"github.com/TIANLI0/THRM/internal/temperature"
	"github.com/TIANLI0/THRM/internal/types"
)

const shutdownOutputGrace = 1500 * time.Millisecond

// Bound time spent in the Windows window callback, including time waiting for
// an in-flight HID transaction. Cancellation invalidates queued work before it
// can touch the device, even if that work only acquires the lock much later.
func (a *CoreApp) startShutdownWork(grace time.Duration, work func(current func() bool)) {
	if a.stopping.Load() || !a.shutdownInProgress.CompareAndSwap(false, true) {
		return
	}
	generation := a.shutdownGeneration.Add(1)
	a.connectGeneration.Add(1)
	a.cancelReconnect()
	done := make(chan struct{})
	a.safeGo("session-shutdown", func() {
		defer close(done)
		a.deviceControlMutex.Lock()
		defer a.deviceControlMutex.Unlock()
		current := func() bool {
			return a.shutdownInProgress.Load() && a.shutdownGeneration.Load() == generation && !a.stopping.Load()
		}
		if current() {
			work(current)
		}
	})
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		a.logInfo("关机输出清理超过 %s，后台继续处理，不阻塞系统关机", grace)
	}
}

func (a *CoreApp) cancelShutdownWork(restore func()) {
	if !a.shutdownInProgress.Swap(false) {
		return
	}
	generation := a.shutdownGeneration.Add(1)
	a.safeGo("session-shutdown-cancelled", func() {
		a.deviceControlMutex.Lock()
		defer a.deviceControlMutex.Unlock()
		if a.shutdownGeneration.Load() != generation || a.shutdownInProgress.Load() || a.stopping.Load() || a.systemSuspended.Load() {
			return
		}
		restore()
	})
}

// BS1 may keep spinning even after a zero target. Avoid leaving its lights off
// and giving the impression that it is powered down.
func supportsHostPowerOutputOff(isBS1 bool) bool {
	return !isBS1
}

func (a *CoreApp) handleSystemShutdown() {
	// IsBS1 takes the device lock. Keep it inside the bounded worker so an
	// in-flight HID transaction cannot stall the Windows session callback.
	a.startShutdownWork(shutdownOutputGrace, func(current func() bool) {
		if !a.deviceManager.IsConnected() || !supportsHostPowerOutputOff(a.deviceManager.IsBS1()) || !current() {
			return
		}
		a.logInfo("系统即将关机：停转并关闭 RGB 灯光，保留挡位灯设置")
		if !a.deviceManager.SetCustomFanSpeed(0) {
			a.logError("系统即将关机：下发 0 转速失败")
		}
		if !current() {
			return
		}
		if a.configManager.Get().LightStrip.Mode != "off" && !a.deviceManager.SetRGBOff() {
			a.logError("系统即将关机：关闭灯光输出失败")
		}
		// 0x48 persists to device flash. Leave the user's gear indicator setting
		// intact so physical gear buttons still have feedback after PC shutdown.
	})
}

func (a *CoreApp) handleShutdownCancelled() {
	a.cancelShutdownWork(func() {
		if !a.deviceManager.IsConnected() {
			// Resume an interrupted connection attempt only if the Core had
			// intended to keep a device connected before shutdown.
			a.mutex.RLock()
			connected := a.isConnected
			a.mutex.RUnlock()
			if connected {
				a.requestReconnect("shutdown-cancelled", []time.Duration{0})
			}
			return
		}
		if !supportsHostPowerOutputOff(a.deviceManager.IsBS1()) {
			return
		}
		a.logInfo("系统取消关机：恢复转速模式、挡位灯及灯效")
		cfg := a.configManager.Get()
		controlTemp := a.latestControlTemp()
		autoRPM := temperature.CalculateTargetRPM(controlTemp, cfg.FanCurve)
		if controlTemp <= 0 {
			curve := cfg.FanCurve
			if len(curve) == 0 {
				curve = types.GetDefaultFanCurve()
			}
			autoRPM = curve[0].RPM
		}
		cfg.ManualGear = supportedManualGear(cfg.ManualGear, a.deviceManager.ManualGearLimit())
		level := a.getRememberedManualLevel(cfg.ManualGear, cfg.ManualLevel)
		if err := restoreSessionOutputs(a.deviceManager, cfg, autoRPM, level); err != nil {
			a.logError("取消关机后恢复配置失败: %v", err)
		}
	})
}

type sessionOutputDevice interface {
	IsBS1() bool
	SetCustomFanSpeed(int) bool
	SetManualGearRPM(string, string, int) bool
	SetGearLight(bool) bool
	SetRGBOn() bool
	SetRGBOff() bool
}

// Shutdown only changes the live speed and output switches. Restore all of
// those for every mode, without re-uploading a program or rewriting settings
// such as startup behavior that shutdown never changed.
func restoreSessionOutputs(device sessionOutputDevice, cfg types.AppConfig, autoRPM int, level string) error {
	var failures []error
	if cfg.AutoControl || cfg.CustomSpeedEnabled {
		rpm := autoRPM
		if !cfg.AutoControl {
			rpm = cfg.CustomSpeedRPM
		}
		if !device.SetCustomFanSpeed(rpm) {
			failures = append(failures, fmt.Errorf("恢复实时转速失败"))
		}
	} else if !device.SetManualGearRPM(cfg.ManualGear, level, cfg.ResolveGearRPM(cfg.ManualGear, level)) {
		failures = append(failures, fmt.Errorf("恢复手动挡位失败"))
	}
	if !device.IsBS1() && !device.SetGearLight(cfg.GearLight) {
		failures = append(failures, fmt.Errorf("恢复挡位灯失败"))
	}
	ok := false
	if cfg.LightStrip.Mode == "off" {
		ok = device.SetRGBOff()
	} else {
		ok = device.SetRGBOn()
	}
	if !ok {
		failures = append(failures, fmt.Errorf("恢复灯光输出失败"))
	}
	return errors.Join(failures...)
}
