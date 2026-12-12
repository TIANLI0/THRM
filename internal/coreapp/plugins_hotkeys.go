package coreapp

import (
	"errors"

	"github.com/TIANLI0/THRM/internal/appmeta"
	"github.com/TIANLI0/THRM/internal/coremsg"
	hotkeysvc "github.com/TIANLI0/THRM/internal/hotkey"
	"github.com/TIANLI0/THRM/internal/ipc"
	"github.com/TIANLI0/THRM/internal/plugins/fnqpowermode"
	"github.com/TIANLI0/THRM/internal/types"
)

func (a *CoreApp) registerPlugins() {
	if a.pluginManager == nil {
		return
	}
	if !a.legionFnQRegistered.CompareAndSwap(false, true) {
		return
	}

	a.pluginManager.Register(fnqpowermode.New(fnqpowermode.Options{
		Logger: a.logger,
		OnModeChange: func(state fnqpowermode.PowerModeState) {
			a.handleLegionPowerModeChange(state)
		},
	}))
}

func (a *CoreApp) applyCachedLegionFnQSupport(cfg *types.AppConfig) bool {
	if cfg == nil || !cfg.LegionFnQSupport.Checked {
		return false
	}

	a.legionFnQSupportChecked.Store(true)
	a.legionFnQSupported.Store(cfg.LegionFnQSupport.Supported)
	a.logInfo("Lenovo Legion Fn+Q host support loaded from config cache: supported=%v", cfg.LegionFnQSupport.Supported)

	if cfg.LegionFnQSupport.Supported {
		a.registerPlugins()
		return false
	}

	return a.normalizeLegionFnQConfigForHost(cfg)
}

func (a *CoreApp) startLegionFnQSupportDetection() {
	a.safeGo("detectLegionFnQSupport", func() {
		supported, hostInfo, err := fnqpowermode.DetectSupport()
		if err != nil {
			a.logError("failed to detect Lenovo Legion Fn+Q host support: %v", err)
			return
		}

		a.cacheLegionFnQSupportResult(supported)
		a.legionFnQSupportChecked.Store(true)
		if !supported {
			a.logInfo("Lenovo Legion Fn+Q plugin skipped: unsupported host (manufacturer=%s model=%s family=%s product=%s)",
				hostInfo.Manufacturer, hostInfo.Model, hostInfo.Family, hostInfo.Product)
			a.disableLegionFnQConfigForUnsupportedHost()
			a.broadcastLegionFnQSupportUpdate(false)
			return
		}

		a.registerPlugins()
		a.legionFnQSupported.Store(true)
		a.broadcastLegionFnQSupportUpdate(true)

		a.mutex.RLock()
		cfg := a.configManager.Get()
		a.mutex.RUnlock()
		a.applyPluginConfig(cfg)
	})
}

func (a *CoreApp) cacheLegionFnQSupportResult(supported bool) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	cfg := a.configManager.Get()
	if cfg.LegionFnQSupport.Checked && cfg.LegionFnQSupport.Supported == supported {
		return
	}

	cfg.LegionFnQSupport = types.LegionFnQSupportCache{
		Checked:   true,
		Supported: supported,
	}
	a.configManager.Set(cfg)
	if err := a.configManager.Save(); err != nil {
		a.logError("保存 Lenovo Legion Fn+Q 支持缓存失败: %v", err)
	}
	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}
}

func (a *CoreApp) disableLegionFnQConfigForUnsupportedHost() {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	cfg := a.configManager.Get()
	if !a.normalizeLegionFnQConfigForHost(&cfg) {
		return
	}

	a.configManager.Set(cfg)
	if err := a.configManager.Save(); err != nil {
		a.logError("保存 Lenovo Legion Fn+Q 配置失败: %v", err)
	}
	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}
}

func (a *CoreApp) broadcastLegionFnQSupportUpdate(supported bool) {
	if a.ipcServer == nil {
		return
	}
	a.ipcServer.BroadcastEvent(ipc.EventLegionFnQSupportUpdate, map[string]any{
		"supported": supported,
	})
}

func (a *CoreApp) handleLegionPowerModeChange(state fnqpowermode.PowerModeState) {
	if !a.legionFnQSupported.Load() {
		return
	}

	a.logInfo("Lenovo Legion Fn+Q power mode changed: raw=%d mapped=%d mode=%s source=%s",
		state.Raw, state.Mapped, state.Mode, state.Source)

	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventLegionPowerModeUpdate, state)
	}

	a.applyLegionFnQFanMapping(state)
}

func (a *CoreApp) applyPluginConfig(cfg types.AppConfig) {
	if a.pluginManager == nil || !a.legionFnQSupported.Load() {
		return
	}

	if cfg.LegionFnQ.Enabled {
		if err := a.pluginManager.Start(fnqpowermode.PluginID); err != nil {
			a.logError("failed to start Lenovo Legion Fn+Q plugin: %v", err)
		}
		return
	}

	if err := a.pluginManager.Stop(fnqpowermode.PluginID); err != nil {
		a.logError("failed to stop Lenovo Legion Fn+Q plugin: %v", err)
	}
}

func (a *CoreApp) applyLegionFnQFanMapping(state fnqpowermode.PowerModeState) {
	cfg := a.configManager.Get()
	cfg.LegionFnQ = types.NormalizeLegionFnQConfig(cfg.LegionFnQ)
	if !cfg.LegionFnQ.Enabled || !cfg.LegionFnQ.TakeOverFan {
		return
	}
	a.mutex.RLock()
	connected := a.isConnected
	a.mutex.RUnlock()
	if !connected {
		a.logDebug("Lenovo Legion Fn+Q takeover skipped: device not connected")
		return
	}

	target, ok := cfg.LegionFnQ.ModeMapping[state.Mode]
	if !ok {
		a.logDebug("Lenovo Legion Fn+Q takeover skipped: no mapping for mode=%s", state.Mode)
		return
	}

	if cfg.AutoControl || cfg.CustomSpeedEnabled {
		// 只改这两个开关，不回写上面取到的整份快照。
		a.mutex.Lock()
		cfg, _ = a.configManager.Mutate(func(cur *types.AppConfig) bool {
			changed := cur.AutoControl || cur.CustomSpeedEnabled
			cur.AutoControl = false
			cur.CustomSpeedEnabled = false
			return changed
		})
		a.mutex.Unlock()
		if err := a.configManager.Save(); err != nil {
			a.logError("failed to save Lenovo Legion Fn+Q takeover config: %v", err)
		}
		if a.ipcServer != nil {
			a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
		}
	}

	a.safeGo("applyLegionFnQFanMapping", func() {
		if ok := a.SetManualGear(target.Gear, target.Level); !ok {
			a.logError("Lenovo Legion Fn+Q takeover failed: mode=%s gear=%s level=%s", state.Mode, target.Gear, target.Level)
			return
		}
		a.logInfo("Lenovo Legion Fn+Q takeover applied: mode=%s gear=%s level=%s", state.Mode, target.Gear, target.Level)
	})
}

func (a *CoreApp) normalizeLegionFnQConfigForHost(cfg *types.AppConfig) bool {
	if cfg == nil || !a.legionFnQSupportChecked.Load() || a.legionFnQSupported.Load() {
		return false
	}

	changed := false
	if cfg.LegionFnQ.Enabled {
		cfg.LegionFnQ.Enabled = false
		changed = true
	}
	if cfg.LegionFnQ.TakeOverFan {
		cfg.LegionFnQ.TakeOverFan = false
		changed = true
	}

	return changed
}

func normalizeHotkeyConfig(cfg *types.AppConfig) bool {
	if cfg == nil {
		return false
	}

	changed := false
	if cfg.ManualGearToggleHotkey != "" {
		if _, _, err := hotkeysvc.ParseShortcut(cfg.ManualGearToggleHotkey); err != nil {
			cfg.ManualGearToggleHotkey = types.GetDefaultConfig(false).ManualGearToggleHotkey
			changed = true
		}
	}
	if cfg.AutoControlToggleHotkey != "" {
		if _, _, err := hotkeysvc.ParseShortcut(cfg.AutoControlToggleHotkey); err != nil {
			cfg.AutoControlToggleHotkey = types.GetDefaultConfig(false).AutoControlToggleHotkey
			changed = true
		}
	}
	if cfg.CurveProfileToggleHotkey != "" {
		if _, _, err := hotkeysvc.ParseShortcut(cfg.CurveProfileToggleHotkey); err != nil {
			cfg.CurveProfileToggleHotkey = types.GetDefaultConfig(false).CurveProfileToggleHotkey
			changed = true
		}
	}

	return changed
}

func normalizeManualGearMemoryConfig(cfg *types.AppConfig) bool {
	if cfg == nil {
		return false
	}

	changed := false
	if cfg.ManualGearLevels == nil {
		cfg.ManualGearLevels = map[string]string{}
		changed = true
	}

	for _, gear := range []string{"静音", "标准", "强劲", "超频"} {
		if level, ok := cfg.ManualGearLevels[gear]; !ok {
			cfg.ManualGearLevels[gear] = "中"
			changed = true
		} else {
			normalized := normalizeManualLevel(level)
			if normalized != level {
				cfg.ManualGearLevels[gear] = normalized
				changed = true
			}
		}
	}

	normalizedCurrent := normalizeManualLevel(cfg.ManualLevel)
	if normalizedCurrent != cfg.ManualLevel {
		cfg.ManualLevel = normalizedCurrent
		changed = true
	}

	if cfg.ManualGear != "" {
		if remembered, ok := cfg.ManualGearLevels[cfg.ManualGear]; !ok || remembered != normalizedCurrent {
			cfg.ManualGearLevels[cfg.ManualGear] = normalizedCurrent
			changed = true
		}
	}

	return changed
}

func (a *CoreApp) applyHotkeyBindings(cfg types.AppConfig) {
	if a.hotkeyManager == nil {
		return
	}
	if err := a.hotkeyManager.UpdateBindings(cfg.ManualGearToggleHotkey, cfg.AutoControlToggleHotkey, cfg.CurveProfileToggleHotkey); err != nil {
		a.logError("更新全局快捷键失败: %v", err)
	}
}

func (a *CoreApp) handleHotkeyAction(action hotkeysvc.Action, shortcut string) {
	a.safeGo("handleHotkeyAction", func() {
		var message string
		success := true

		switch action {
		case hotkeysvc.ActionToggleManualGear:
			msg, err := a.toggleManualGearByHotkey()
			if err != nil {
				success = false
				message = hotkeyErrorMessage(err)
			} else {
				message = msg
			}
		case hotkeysvc.ActionToggleAutoMode:
			msg, err := a.toggleAutoControlByHotkey()
			if err != nil {
				success = false
				message = hotkeyErrorMessage(err)
			} else {
				message = msg
			}
		case hotkeysvc.ActionToggleCurveProfile:
			msg, err := a.toggleCurveProfileByHotkey()
			if err != nil {
				success = false
				message = hotkeyErrorMessage(err)
			} else {
				message = msg
			}
		default:
			success = false
			message = coremsg.T(coremsg.HotkeyUnknownAction)
		}

		if a.ipcServer != nil {
			a.ipcServer.BroadcastEvent(ipc.EventHotkeyTriggered, map[string]any{
				"action":   string(action),
				"shortcut": shortcut,
				"success":  success,
				"message":  message,
			})
		}

		title := coremsg.Tf(coremsg.HotkeyTitle, appmeta.AppName)
		if !success {
			title = coremsg.Tf(coremsg.HotkeyFailedTitle, appmeta.AppName)
		}
		if a.notifier != nil {
			a.notifier.Notify(title, message)
		}
	})
}

// hotkeyMessageError 携带已按当前语言生成的快捷键失败文案，Unwrap 保留原始错误。
type hotkeyMessageError struct {
	msg string
	err error
}

func (e *hotkeyMessageError) Error() string { return e.msg }
func (e *hotkeyMessageError) Unwrap() error { return e.err }

// hotkeyErrorMessage 把快捷键动作的错误转成面向用户的文案（同时用于系统通知和 GUI 提示）。
// 已知错误按当前语言给出译文；其余错误保留原文，在非中文界面下加一句本地化前缀。
// 中文界面下输出与此前的 err.Error() 逐字一致。
func hotkeyErrorMessage(err error) string {
	var localized *hotkeyMessageError
	switch {
	case errors.As(err, &localized):
		return localized.msg
	case errors.Is(err, errNoCurveProfiles):
		return coremsg.T(coremsg.HotkeyNoCurveProfiles)
	case errors.Is(err, errAutoControlBlockedByCustomSpeed):
		return coremsg.T(coremsg.HotkeyAutoBlockedByCustomRPM)
	default:
		return coremsg.Tf(coremsg.HotkeyActionFailed, err.Error())
	}
}

func (a *CoreApp) toggleCurveProfileByHotkey() (string, error) {
	profile, err := a.CycleFanCurveProfile()
	if err != nil {
		return "", err
	}
	return coremsg.Tf(coremsg.HotkeyCurveSwitched, curveDisplayName(profile.ID, profile.Name)), nil
}

func (a *CoreApp) toggleAutoControlByHotkey() (string, error) {
	cfg := a.configManager.Get()
	target := !cfg.AutoControl
	if err := a.SetAutoControl(target); err != nil {
		return "", err
	}
	if target {
		return coremsg.T(coremsg.HotkeyAutoOn), nil
	}
	return coremsg.T(coremsg.HotkeyAutoOff), nil
}

func (a *CoreApp) toggleManualGearByHotkey() (string, error) {
	cfg := a.configManager.Get()

	if cfg.AutoControl {
		// 下面马上会下发新挡位，不能再让 SetAutoControl 异步恢复旧挡位与之竞争。
		if err := a.setAutoControl(false, false); err != nil {
			return "", &hotkeyMessageError{msg: coremsg.T(coremsg.HotkeySwitchManualFailed) + ": " + err.Error(), err: err}
		}
	}

	nextGear, nextLevel := a.getNextManualGearWithMemory(cfg.ManualGear, cfg.ManualLevel, a.deviceManager.GetCurrentFanData(), a.deviceManager.ManualGearLimit())
	if ok := a.SetManualGear(nextGear, nextLevel); !ok {
		if cfg.AutoControl {
			if err := a.SetAutoControl(true); err != nil {
				a.logError("切挡失败后恢复智能变频失败: %v", err)
			}
		}
		return "", &hotkeyMessageError{msg: coremsg.T(coremsg.HotkeyApplyGearFailed)}
	}

	// 挡位标识是协议值（中文），只在展示时换成当前语言的名称。
	gearName, levelName := coremsg.GearName(nextGear), coremsg.LevelName(nextLevel)
	rpm := cfg.ResolveGearRPM(nextGear, nextLevel)
	if rpm > 0 {
		return coremsg.Tf(coremsg.HotkeyManualGearRPM, gearName, levelName, rpm), nil
	}
	return coremsg.Tf(coremsg.HotkeyManualGear, gearName, levelName), nil
}

func (a *CoreApp) getNextManualGearWithMemory(currentGear, currentLevel string, data *types.FanData, limit int) (string, string) {
	// Keep sub-level memory tied to the saved gear, even after a hardware button press.
	a.rememberManualGearLevel(currentGear, currentLevel)
	if data != nil && data.CurrentMode&1 == 0 && data.SelectedGear > 0 && data.SelectedGear <= limit {
		currentGear = types.ManualGearOrder[data.SelectedGear-1]
	}
	next := 0
	if idx, ok := types.GearIndex(currentGear); ok && idx < limit {
		next = (idx + 1) % limit
	}
	gear := types.ManualGearOrder[next]
	return gear, a.getRememberedManualLevel(gear, currentLevel)
}

func normalizeManualLevel(level string) string {
	if level == "低" || level == "中" || level == "高" {
		return level
	}
	return "中"
}

func cloneManualGearLevels(source map[string]string) map[string]string {
	cloned := map[string]string{}
	for _, gear := range []string{"静音", "标准", "强劲", "超频"} {
		if source == nil {
			cloned[gear] = "中"
			continue
		}
		cloned[gear] = normalizeManualLevel(source[gear])
	}
	return cloned
}

func (a *CoreApp) syncManualGearLevelMemory(cfg types.AppConfig) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	a.syncManualGearLevelMemoryLocked(cfg)
}

func (a *CoreApp) syncManualGearLevelMemoryLocked(cfg types.AppConfig) {

	if a.manualGearLevelMemory == nil {
		a.manualGearLevelMemory = map[string]string{}
	}

	defaultLevel := normalizeManualLevel(cfg.ManualLevel)
	for _, gear := range []string{"静音", "标准", "强劲", "超频"} {
		if fromCfg, ok := cfg.ManualGearLevels[gear]; ok {
			a.manualGearLevelMemory[gear] = normalizeManualLevel(fromCfg)
			continue
		}
		a.manualGearLevelMemory[gear] = defaultLevel
	}

	a.manualGearLevelMemory[cfg.ManualGear] = normalizeManualLevel(cfg.ManualLevel)
}

func (a *CoreApp) rememberManualGearLevel(gear, level string) {
	if gear != "静音" && gear != "标准" && gear != "强劲" && gear != "超频" {
		return
	}

	a.mutex.Lock()
	defer a.mutex.Unlock()

	if a.manualGearLevelMemory == nil {
		a.manualGearLevelMemory = map[string]string{}
	}
	a.manualGearLevelMemory[gear] = normalizeManualLevel(level)
}

func (a *CoreApp) getRememberedManualLevel(gear, fallback string) string {
	a.mutex.RLock()
	defer a.mutex.RUnlock()

	if a.manualGearLevelMemory == nil {
		return normalizeManualLevel(fallback)
	}
	if level, ok := a.manualGearLevelMemory[gear]; ok {
		return normalizeManualLevel(level)
	}
	return normalizeManualLevel(fallback)
}
