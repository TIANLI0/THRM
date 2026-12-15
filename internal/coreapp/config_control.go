package coreapp

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/TIANLI0/THRM/internal/appmeta"
	"github.com/TIANLI0/THRM/internal/config"
	"github.com/TIANLI0/THRM/internal/curveprofiles"
	"github.com/TIANLI0/THRM/internal/ipc"
	"github.com/TIANLI0/THRM/internal/smartcontrol"
	"github.com/TIANLI0/THRM/internal/types"
)

func runtimeDebugInfo() map[string]any {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	toMB := func(value uint64) float64 {
		return float64(value) / (1024 * 1024)
	}

	lastGC := ""
	if mem.LastGC > 0 {
		lastGC = time.Unix(0, int64(mem.LastGC)).Format("2006-01-02 15:04:05")
	}

	return map[string]any{
		"goroutines":     runtime.NumGoroutine(),
		"allocMB":        toMB(mem.Alloc),
		"heapAllocMB":    toMB(mem.HeapAlloc),
		"heapInUseMB":    toMB(mem.HeapInuse),
		"heapIdleMB":     toMB(mem.HeapIdle),
		"heapReleasedMB": toMB(mem.HeapReleased),
		"stackInUseMB":   toMB(mem.StackInuse),
		"sysMB":          toMB(mem.Sys),
		"heapObjects":    mem.HeapObjects,
		"nextGCMB":       toMB(mem.NextGC),
		"numGC":          mem.NumGC,
		"lastGC":         lastGC,
		"gccpFraction":   mem.GCCPUFraction,
		"pauseTotalMs":   float64(mem.PauseTotalNs) / 1_000_000,
	}
}

// UpdateConfig 更新配置
func (a *CoreApp) UpdateConfig(cfg types.AppConfig) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	oldCfg := a.configManager.Get()
	if len(cfg.FanCurveProfiles) == 0 && len(oldCfg.FanCurveProfiles) > 0 {
		cfg.FanCurveProfiles = curveprofiles.CloneProfiles(oldCfg.FanCurveProfiles)
		cfg.ActiveFanCurveProfileID = oldCfg.ActiveFanCurveProfileID
	}
	cfg.LegionFnQSupport = oldCfg.LegionFnQSupport
	// 飞智兼容开关由 SetFlydigiCompat 独占维护：它要连带改写设备安全描述符，
	// 让通用的 UpdateConfig 也能改会让配置和系统实际状态脱节。
	cfg.FlydigiCompat = oldCfg.FlydigiCompat
	// 界面语言由 SetUILanguage 独占维护：GUI 手上的配置副本可能早于最近一次语言切换，
	// 采信入参会让任意一次设置改动把托盘和通知的语言静默回退。
	cfg.UILanguage = oldCfg.UILanguage
	cfg.ManualGearLevels = cloneManualGearLevels(oldCfg.ManualGearLevels)
	// 保留时长由专用接口独占维护，以记录器的实际状态为准：GUI 手上的配置副本可能还是
	// 改动之前的值，采信入参会让"改完保留时长后又动了别的设置"把用户的选择静默回退。
	cfg.TemperatureHistoryRetentionHours = a.historyRetentionHours(oldCfg)
	// 学习结果由核心的控温循环独占维护：GUI 手上的配置副本最多每 25 秒才同步一次，
	// 采信入参会让任意一次设置改动把这段时间学到的偏移静默回退。清空走 ResetLearnedOffsets。
	preserveLearnedState(&cfg.SmartControl, oldCfg.SmartControl)
	// 前端模型可能未携带按曲线方案记忆的映射字段，避免整表被清空
	if cfg.SmartControl.TargetTempByProfile == nil {
		cfg.SmartControl.TargetTempByProfile = oldCfg.SmartControl.TargetTempByProfile
	}
	if cfg.SmartControl.LearningBiasByProfile == nil {
		cfg.SmartControl.LearningBiasByProfile = oldCfg.SmartControl.LearningBiasByProfile
	}
	cfg.RTSS = normalizeUpdatedRTSSConfig(cfg.RTSS, oldCfg.RTSS)
	cfg.LightStrip, _ = normalizeLightStripConfig(cfg.LightStrip)
	cfg.ThemeMode = types.NormalizeThemeMode(cfg.ThemeMode)
	cfg.TempSource = types.NormalizeTempSource(cfg.TempSource)
	cfg.GpuDevice = types.NormalizeDeviceSelection(cfg.GpuDevice)
	cfg.CpuSensor = types.NormalizeSensorSelection(cfg.CpuSensor)
	cfg.CpuSensors = types.NormalizeSensorSelections(cfg.CpuSensors)
	cfg.GpuSensor = types.NormalizeSensorSelection(cfg.GpuSensor)
	cfg.WindowBlur = types.NormalizeWindowBlur(cfg.WindowBlur)
	curveprofiles.NormalizeConfig(&cfg)
	if idx := curveprofiles.FindIndex(cfg.FanCurveProfiles, cfg.ActiveFanCurveProfileID); idx >= 0 {
		cfg.FanCurveProfiles[idx].Curve = curveprofiles.CloneCurve(cfg.FanCurve)
	}
	if oldCfg.ActiveFanCurveProfileID == cfg.ActiveFanCurveProfileID {
		remapCurveOffsets(&cfg, cfg.ActiveFanCurveProfileID, oldCfg.FanCurve, cfg.FanCurve)
	}
	syncSmartControlOffsetsForActiveProfile(&cfg)
	cfg.SmartControl, _ = smartcontrol.NormalizeConfig(cfg.SmartControl, cfg.FanCurve, cfg.DebugMode)
	storeSmartControlOffsetsForActiveProfile(&cfg)
	cfg.LegionFnQ = types.NormalizeLegionFnQConfig(cfg.LegionFnQ)
	if a.legionFnQSupportChecked.Load() && !a.legionFnQSupported.Load() && (cfg.LegionFnQ.Enabled || cfg.LegionFnQ.TakeOverFan) {
		return fmt.Errorf("Lenovo Legion Fn+Q 仅支持拯救者设备")
	}
	normalizeHotkeyConfig(&cfg)
	normalizeManualGearMemoryConfig(&cfg)
	types.NormalizeManualGearRPM(&cfg)
	normalizeFanFeatureConfig(&cfg)

	cfg.ConfigPath = oldCfg.ConfigPath
	if err := a.configManager.Update(cfg); err != nil {
		return err
	}
	a.syncManualGearLevelMemoryLocked(cfg)
	a.applyTrayVisibility(cfg)
	a.applyHotkeyBindings(cfg)
	a.applyPluginConfig(cfg)
	if a.rtssPublisher != nil {
		a.rtssPublisher.Configure(cfg.RTSS.Enabled, time.Duration(cfg.RTSS.UpdateIntervalMS)*time.Millisecond)
		a.rtssPublisher.SetPosition(cfg.RTSS.PositionMode, cfg.RTSS.PositionX, cfg.RTSS.PositionY)
	}
	return nil
}

func normalizeUpdatedRTSSConfig(next, previous types.RTSSConfig) types.RTSSConfig {
	// Older GUI clients do not send the nested RTSS object. Preserve the stored
	// settings instead of disabling OSD output when they update another field.
	if next.UpdateIntervalMS == 0 {
		next = previous
	}
	if next.PositionMode == "" {
		next.PositionMode = previous.PositionMode
		next.PositionX = previous.PositionX
		next.PositionY = previous.PositionY
	}
	next, _ = types.NormalizeRTSSConfig(next)
	return next
}

// PreviewRTSSPosition updates the active OSD cursor without persisting the
// configuration. The GUI uses it while a pointer or key is held, then commits
// the final coordinates through UpdateConfig once the interaction stops.
func (a *CoreApp) PreviewRTSSPosition(mode string, x, y int) {
	cfg := a.configManager.Get().RTSS
	cfg.PositionMode = mode
	cfg.PositionX = x
	cfg.PositionY = y
	cfg, _ = types.NormalizeRTSSConfig(cfg)
	if a.rtssPublisher != nil {
		a.rtssPublisher.SetPosition(cfg.PositionMode, cfg.PositionX, cfg.PositionY)
	}
}

func (a *CoreApp) SetTemperatureHistoryEnabled(enabled bool) error {
	if err := a.tempHistory.SetEnabled(enabled); err != nil {
		return err
	}
	return nil
}

// historyRetentionHours 返回当前生效的保留时长：优先取记录器的实际状态，
// 记录器缺失时（单测里直接构造的 CoreApp）退回配置里的值。
func (a *CoreApp) historyRetentionHours(cfg types.AppConfig) int {
	if a.tempHistory != nil {
		return a.tempHistory.RetentionHours()
	}
	return types.NormalizeTemperatureHistoryRetentionHours(cfg.TemperatureHistoryRetentionHours)
}

// SetTemperatureHistoryRetentionHours 调整温度历史后台保留时长(小时)并持久化到配置。
func (a *CoreApp) SetTemperatureHistoryRetentionHours(hours int) error {
	hours = types.NormalizeTemperatureHistoryRetentionHours(hours)
	if err := a.tempHistory.SetRetentionHours(hours); err != nil {
		return err
	}
	a.mutex.Lock()
	cfg := a.configManager.Get()
	cfg.TemperatureHistoryRetentionHours = hours
	err := a.configManager.Update(cfg)
	a.mutex.Unlock()

	// 广播出去，避免 GUI 手上的配置副本继续拿着旧值显示。
	if err == nil && a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}
	return err
}

// SetFanCurve 设置风扇曲线
func (a *CoreApp) SetFanCurve(curve []types.FanCurvePoint) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	if err := config.ValidateFanCurve(curve); err != nil {
		return err
	}

	cfg := a.configManager.Get()
	curveprofiles.NormalizeConfig(&cfg)
	remapCurveOffsets(&cfg, cfg.ActiveFanCurveProfileID, cfg.FanCurve, curve)
	cfg.FanCurve = curveprofiles.CloneCurve(curve)
	idx := curveprofiles.FindIndex(cfg.FanCurveProfiles, cfg.ActiveFanCurveProfileID)
	if idx >= 0 {
		cfg.FanCurveProfiles[idx].Curve = curveprofiles.CloneCurve(cfg.FanCurve)
	}
	syncSmartControlOffsetsForActiveProfile(&cfg)
	cfg.SmartControl, _ = smartcontrol.NormalizeConfig(cfg.SmartControl, cfg.FanCurve, cfg.DebugMode)
	storeSmartControlOffsetsForActiveProfile(&cfg)
	return a.configManager.Update(cfg)
}

// ResetLearnedOffsets 清空学习到的曲线偏移。
func (a *CoreApp) ResetLearnedOffsets() error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	cfg := a.configManager.Get()
	cfg.SmartControl = smartcontrol.ResetLearnedState(cfg.SmartControl, cfg.FanCurve)
	storeSmartControlOffsetsForActiveProfile(&cfg)
	if err := a.configManager.Update(cfg); err != nil {
		return err
	}
	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}
	a.logInfo("已重置学习偏移")
	return nil
}

// SetAutoControl 设置智能变频
func (a *CoreApp) SetAutoControl(enabled bool) error {
	return a.setAutoControl(enabled, true)
}

// setAutoControl 关闭智能变频时，applyGear 决定是否异步恢复设备当前挡位。
// 调用方紧接着就要设置新挡位时必须传 false：否则两次写入同时抢设备锁，
// 旧挡位可能后落地，配置和通知显示新挡位而设备仍在旧挡位。
func (a *CoreApp) setAutoControl(enabled, applyGear bool) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	cfg := a.configManager.Get()

	if enabled && cfg.CustomSpeedEnabled {
		return errAutoControlBlockedByCustomSpeed
	}

	changed := cfg.AutoControl != enabled
	cfg.AutoControl = enabled

	if enabled {
		a.deviceModeMu.Lock()
		a.userSetAutoControl = true
		a.deviceModeMu.Unlock()
	}

	if !enabled && applyGear && a.isConnected {
		a.safeGo("applyCurrentGearSetting", func() {
			a.applyCurrentGearSetting()
		})
	}

	a.configManager.Set(cfg)
	err := a.configManager.Save()

	if changed {
		a.recordSmartControlTimelineEvent(enabled)
	}

	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}

	return err
}

// A saved gear may belong to another cooler. Clamp only the command being
// replayed, preserving the user's profile for when that device returns.
func supportedManualGear(gear string, limit int) string {
	if idx, ok := types.GearIndex(gear); ok && idx >= limit {
		return types.ManualGearOrder[limit-1]
	}
	return gear
}

// applyCurrentGearSetting 应用当前挡位设置
func (a *CoreApp) applyCurrentGearSetting() {
	fanData := a.deviceManager.GetCurrentFanData()
	if fanData == nil {
		return
	}

	cfg := a.configManager.Get()
	setGear := fanData.SetGear
	if _, valid := types.GearIndex(setGear); !valid {
		setGear = cfg.ManualGear
	}
	setGear = supportedManualGear(setGear, a.deviceManager.ManualGearLimit())
	level := a.getRememberedManualLevel(setGear, cfg.ManualLevel)
	rpm := cfg.ResolveGearRPM(setGear, level)

	// 与其它写入一样经过挂起屏障，也和正在进行的控温写入串行。
	if !a.lockDeviceControlIfReady() {
		return
	}
	defer a.deviceControlMutex.Unlock()
	a.logInfo("应用当前挡位设置: %s %s (%d RPM)", setGear, level, rpm)
	a.deviceManager.SetManualGearRPM(setGear, level, rpm)
}

// SetManualGear 设置手动挡位
func (a *CoreApp) SetManualGear(gear, level string) bool {
	cfg := a.configManager.Get()
	cfg.ManualGear = gear
	cfg.ManualLevel = level
	cfg.ManualGearLevels = cloneManualGearLevels(cfg.ManualGearLevels)
	cfg.ManualGearLevels[gear] = normalizeManualLevel(level)
	types.NormalizeManualGearRPM(&cfg)
	rpm := cfg.ResolveGearRPM(gear, level)
	if !a.lockDeviceControlIfReady() {
		return false
	}
	applied := a.deviceManager.SetManualGearRPM(gear, level, rpm)
	a.deviceControlMutex.Unlock()
	if !applied {
		return false
	}
	if err := a.configManager.Update(cfg); err != nil {
		a.logError("保存手动挡位配置失败: %v", err)
		return false
	}
	a.rememberManualGearLevel(gear, level)

	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}

	return true
}

// SetCustomSpeed 设置自定义转速
func (a *CoreApp) SetCustomSpeed(enabled bool, rpm int) error {
	if enabled && (rpm < 0 || rpm > 5000) {
		return fmt.Errorf("自定义转速需在 0..5000 RPM 之间")
	}
	if err := a.applyCustomSpeedChange(enabled, rpm); err != nil {
		return err
	}

	a.mutex.Lock()
	latestCfg := a.configManager.Get()
	err := a.configManager.Save()
	a.mutex.Unlock()

	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, latestCfg)
	}

	return err
}

func (a *CoreApp) applyCustomSpeedChange(enabled bool, rpm int) error {
	// Read the current mode and gear after acquiring the control barrier, so
	// queued enable/disable requests cannot use an obsolete configuration.
	a.deviceControlMutex.Lock()
	defer a.deviceControlMutex.Unlock()
	cfg := a.configManager.Get()
	a.mutex.RLock()
	connected := a.isConnected
	a.mutex.RUnlock()
	if connected {
		if !a.isDeviceControlReady() {
			if enabled {
				return fmt.Errorf("设备尚未就绪或正在挂起")
			}
			// Disabling is also a persistent user intent while disconnected or
			// suspended; it must not be replayed as custom speed on reconnect.
		} else {
			cfg.ManualGear = supportedManualGear(cfg.ManualGear, a.deviceManager.ManualGearLimit())
			level := a.getRememberedManualLevel(cfg.ManualGear, cfg.ManualLevel)
			if err := applyCustomSpeedMode(a.deviceManager, cfg, enabled, rpm, level); err != nil {
				return err
			}
		}
	}
	// Publish before releasing the control barrier, preventing the automatic
	// loop or reconnect replay from restoring the old realtime target.
	a.commitCustomSpeedConfig(enabled, rpm)
	return nil
}

type customSpeedController interface {
	SetCustomFanSpeed(int) bool
	SetManualGearRPM(string, string, int) bool
}

func applyCustomSpeedMode(controller customSpeedController, cfg types.AppConfig, enabled bool, rpm int, level string) error {
	if enabled {
		if !controller.SetCustomFanSpeed(rpm) {
			return fmt.Errorf("固件拒绝了自定义转速设置")
		}
		return nil
	}
	if !cfg.CustomSpeedEnabled && cfg.AutoControl {
		return nil // idempotent disable must not interrupt an active automatic curve
	}
	// 0x08/0x26 already leave realtime mode and select a gear (BS1: 0x08).
	// A preceding SetFanSpeed(0) only writes another realtime target. Requiring
	// its ACK could prevent the actual mode exit, and briefly stops the fan.
	if !controller.SetManualGearRPM(cfg.ManualGear, level, cfg.ResolveGearRPM(cfg.ManualGear, level)) {
		return fmt.Errorf("恢复手动挡位失败")
	}
	return nil
}

// commitCustomSpeedConfig 只改写自定义转速相关字段（不落盘）。
func (a *CoreApp) commitCustomSpeedConfig(enabled bool, rpm int) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	a.configManager.Mutate(func(cfg *types.AppConfig) bool {
		if enabled {
			cfg.AutoControl = false
			cfg.CustomSpeedEnabled = true
			cfg.CustomSpeedRPM = rpm
		} else {
			cfg.CustomSpeedEnabled = false
		}
		return true
	})
}

// SetGearLight 设置挡位灯
func (a *CoreApp) SetGearLight(enabled bool) bool {
	if !a.deviceManager.SetGearLight(enabled) {
		return false
	}

	cfg := a.configManager.Get()
	cfg.GearLight = enabled
	a.configManager.Update(cfg)

	// 广播配置更新
	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}
	return true
}

// SetPowerOnStart 设置通电自启动
func (a *CoreApp) SetPowerOnStart(enabled bool) bool {
	if !a.deviceManager.SetPowerOnStart(enabled) {
		return false
	}

	cfg := a.configManager.Get()
	cfg.PowerOnStart = enabled
	a.configManager.Update(cfg)

	// 广播配置更新
	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}
	return true
}

// SetSmartStartStop 设置智能启停
func (a *CoreApp) SetSmartStartStop(mode string) bool {
	if !a.deviceManager.SetSmartStartStop(mode) {
		return false
	}

	cfg := a.configManager.Get()
	cfg.SmartStartStop = mode
	a.configManager.Update(cfg)

	// 广播配置更新
	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}
	return true
}

// SetBrightness 设置亮度
func (a *CoreApp) SetBrightness(percentage int) bool {
	if percentage < 0 || percentage > 100 {
		return false
	}
	cfg := a.configManager.Get()
	lightCfg, _ := normalizeLightStripConfig(cfg.LightStrip)
	lightCfg.Brightness = percentage
	return a.SetLightStrip(lightCfg) == nil
}

// SetLightStrip 设置灯带
func (a *CoreApp) SetLightStrip(lightCfg types.LightStripConfig) error {
	lightCfg, _ = normalizeLightStripConfig(lightCfg)

	// 灯效下发是少数会连续写十几帧的操作，失败或卡住时界面只会显示一句
	// "设置灯带失败"。这里把模式与耗时记下来，事后才查得动。
	started := time.Now()
	a.logInfo("应用灯效: mode=%s 亮度=%d", lightCfg.Mode, lightCfg.Brightness)

	a.mutex.RLock()
	connected := a.isConnected
	a.mutex.RUnlock()
	if connected {
		if !a.lockDeviceControlIfReady() {
			a.logError("应用灯效失败: 设备尚未就绪或正在挂起")
			return fmt.Errorf("设备尚未就绪或正在挂起")
		}
		err := a.applyLightStripToDevice(lightCfg)
		a.deviceControlMutex.Unlock()
		if err != nil {
			a.logError("应用灯效失败: mode=%s 耗时 %v: %v",
				lightCfg.Mode, time.Since(started).Round(time.Millisecond), err)
			return err
		}
		a.logInfo("灯效已下发: mode=%s 耗时 %v",
			lightCfg.Mode, time.Since(started).Round(time.Millisecond))
	} else {
		a.logInfo("应用灯效: 设备未连接，仅保存配置")
	}

	// Persist only after a connected device has acknowledged the complete RGB
	// upload; otherwise a rejected write would make the UI claim a state that
	// was never applied. Offline changes are intentionally saved for reconnect.
	a.mutex.Lock()
	cfg := a.configManager.Get()
	cfg.LightStrip = lightCfg
	cfg.Brightness = lightCfg.Brightness
	a.configManager.Set(cfg)
	saveErr := a.configManager.Save()
	a.mutex.Unlock()
	if saveErr != nil {
		return saveErr
	}

	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}

	return nil
}

// GetSmartLightStatus 返回智能温控灯效当前区间。没有灯带时返回未生效状态。
func (a *CoreApp) GetSmartLightStatus() types.SmartTempLightStatus {
	if !a.deviceManager.HasLightStrip() {
		return types.SmartTempLightStatus{BandIndex: -1}
	}
	return a.deviceManager.SmartTempLightStatus()
}

// broadcastSmartLightStatus 在区间发生变化时推送一次状态。调用方需保证自己刚刚
// 更新过灯效，避免每个温度采样都序列化一遍。
func (a *CoreApp) broadcastSmartLightStatus() {
	if a.ipcServer == nil {
		return
	}
	status := a.GetSmartLightStatus()
	a.mutex.Lock()
	// 不比较 Temperature：它每个采样周期都在变，整体比较等于每周期都广播一次。
	last := a.lastSmartLightStatus
	unchanged := last.Active == status.Active && last.BandIndex == status.BandIndex && last.Preset == status.Preset
	a.lastSmartLightStatus = status
	a.mutex.Unlock()
	if unchanged {
		return
	}
	a.ipcServer.BroadcastEvent(ipc.EventSmartLightUpdate, status)
}

func (a *CoreApp) applyConfiguredLightStrip() error {
	cfg := a.configManager.Get()
	lightCfg, changed := normalizeLightStripConfig(cfg.LightStrip)

	if changed {
		cfg.LightStrip = lightCfg
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存灯带默认配置失败: %v", err)
		}
	}

	return a.applyLightStripToDevice(lightCfg)
}

// applyLightStripToDevice runs while deviceControlMutex is held. Smart-temp
// mode starts with firmware preset 1, then immediately catches up to the latest
// known computer temperature instead of waiting for the next monitor tick.
func (a *CoreApp) applyLightStripToDevice(lightCfg types.LightStripConfig) error {
	if err := a.deviceManager.SetLightStrip(lightCfg); err != nil {
		return err
	}
	if lightCfg.Mode != "smart_temp" {
		return nil
	}
	a.mutex.RLock()
	maxTemperature := a.currentTemp.MaxTemp
	a.mutex.RUnlock()
	if maxTemperature <= 0 {
		return nil
	}
	err := a.deviceManager.UpdateSmartTemperatureLight(maxTemperature)
	a.broadcastSmartLightStatus()
	return err
}

func normalizeLightStripConfig(cfg types.LightStripConfig) (types.LightStripConfig, bool) {
	defaults := types.GetDefaultLightStripConfig()
	changed := false

	if cfg.Mode == "" {
		cfg.Mode = defaults.Mode
		changed = true
	}
	if cfg.Speed == "" {
		cfg.Speed = defaults.Speed
		changed = true
	}
	if cfg.Brightness < 0 || cfg.Brightness > 100 {
		cfg.Brightness = defaults.Brightness
		changed = true
	}
	if len(cfg.Colors) == 0 {
		cfg.Colors = defaults.Colors
		changed = true
	}

	bands, bandsChanged := types.NormalizeSmartTempLightBands(cfg.SmartTempBands)
	if bandsChanged {
		cfg.SmartTempBands = bands
		changed = true
	}
	if cfg.SmartTempHysteresis < 0 || cfg.SmartTempHysteresis > types.SmartTempLightMaxHysteresis {
		cfg.SmartTempHysteresis = defaults.SmartTempHysteresis
		changed = true
	}

	return cfg, changed
}

// SetWindowsAutoStart 设置Windows自启动
func (a *CoreApp) SetWindowsAutoStart(enable bool) error {
	err := a.autostartManager.SetWindowsAutoStart(enable)
	if err == nil {
		a.persistWindowsAutoStart(enable)
	}
	return err
}

// persistWindowsAutoStart 记录自启动开关并广播。只改这一个字段，不回写整份旧快照。
func (a *CoreApp) persistWindowsAutoStart(enable bool) {
	cfg, changed := a.configManager.Mutate(func(cfg *types.AppConfig) bool {
		if cfg.WindowsAutoStart == enable {
			return false
		}
		cfg.WindowsAutoStart = enable
		return true
	})
	if !changed {
		return
	}
	if err := a.configManager.Save(); err != nil {
		a.logError("保存自启动配置失败: %v", err)
	}
	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}
}

// GetDebugInfo 获取调试信息
func (a *CoreApp) GetDebugInfo() map[string]any {
	a.mutex.RLock()
	debugMode := a.debugMode
	isConnected := a.isConnected
	a.mutex.RUnlock()

	info := map[string]any{
		"debugMode":               debugMode,
		"trayReady":               a.trayManager.IsReady(),
		"trayInitialized":         a.trayManager.IsInitialized(),
		"trayEnabled":             a.trayManager.IsEnabled(),
		"isConnected":             isConnected,
		"autoReconnectSuppressed": a.autoReconnectSuppressed.Load(),
		"legionFnQSupported":      a.legionFnQSupported.Load(),
		"guiLastResponse":         time.Unix(atomic.LoadInt64(&a.guiLastResponse), 0).Format("2006-01-02 15:04:05"),
		"monitoringTemp":          a.monitoringTemp.Load(),
		"autoStartLaunch":         a.isAutoStartLaunch,
		"hasGUIClients":           a.ipcServer != nil && a.ipcServer.HasClients(),
		"pawnIOInstallerPath":     appmeta.FirstExistingPath(appmeta.PawnIOInstallerCandidates(config.GetInstallDir())),
		"runtime":                 runtimeDebugInfo(),
	}
	if a.pluginManager != nil {
		info["plugins"] = a.pluginManager.Statuses()
	}
	return info
}

// SetDebugMode 设置调试模式
func (a *CoreApp) SetDebugMode(enabled bool) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	cfg := a.configManager.Get()
	cfg.DebugMode = enabled
	syncSmartControlOffsetsForActiveProfile(&cfg)
	cfg.SmartControl, _ = smartcontrol.NormalizeConfig(cfg.SmartControl, cfg.FanCurve, enabled)
	storeSmartControlOffsetsForActiveProfile(&cfg)
	a.debugMode = enabled
	a.deviceManager.SetDebugCapture(enabled)

	if a.logger != nil {
		a.logger.SetDebugMode(enabled)
		if enabled {
			a.logger.Info("调试模式已开启，后续日志将包含调试级别")
		} else {
			a.logger.Info("调试模式已关闭，调试级别日志将被忽略")
		}
	}

	a.configManager.Set(cfg)
	if err := a.configManager.Save(); err != nil {
		return err
	}

	if a.ipcServer != nil {
		a.ipcServer.BroadcastEvent(ipc.EventConfigUpdate, cfg)
	}

	return nil
}

func (a *CoreApp) SendDeviceDebugCommand(hexCommand string, waitMs int) (types.DeviceDebugCommandResult, error) {
	a.mutex.RLock()
	debugMode := a.debugMode
	a.mutex.RUnlock()
	if !debugMode {
		return types.DeviceDebugCommandResult{}, fmt.Errorf("请先开启调试模式")
	}
	return a.deviceManager.SendDebugCommand(hexCommand, waitMs)
}

func (a *CoreApp) GetDeviceDebugFrames() []types.DeviceDebugFrame {
	return a.deviceManager.GetDebugFrames()
}
