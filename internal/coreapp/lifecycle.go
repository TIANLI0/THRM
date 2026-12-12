package coreapp

import (
	"os"
	"time"

	"github.com/TIANLI0/THRM/internal/appmeta"
	"github.com/TIANLI0/THRM/internal/autostart"
	"github.com/TIANLI0/THRM/internal/config"
	"github.com/TIANLI0/THRM/internal/curveprofiles"
	"github.com/TIANLI0/THRM/internal/device"
	"github.com/TIANLI0/THRM/internal/ipc"
	"github.com/TIANLI0/THRM/internal/logger"
	"github.com/TIANLI0/THRM/internal/powernotify"
	"github.com/TIANLI0/THRM/internal/smartcontrol"
	"github.com/TIANLI0/THRM/internal/tray"
	"github.com/TIANLI0/THRM/internal/types"
	"github.com/TIANLI0/THRM/internal/version"
)

func (a *CoreApp) toggleAutoControlFromTray() bool {
	target := !a.configManager.Get().AutoControl
	if err := a.SetAutoControl(target); err != nil {
		a.logError("托盘切换智能变频失败: %v", err)
		if a.notifier != nil {
			a.notifier.TrayError(appmeta.AppName, hotkeyErrorMessage(err))
		}
	}
	return a.configManager.Get().AutoControl
}

// Start 启动核心服务
func (a *CoreApp) Start() error {
	a.logInfo("=== THRM 核心服务启动 ===")
	a.logInfo("版本: %s", version.Get())
	a.logInfo("安装目录: %s", config.GetInstallDir())
	a.logInfo("调试模式: %v", a.debugMode)
	a.logInfo("当前工作目录: %s", config.GetCurrentWorkingDir())

	// 检测是否为自启动
	a.isAutoStartLaunch = autostart.DetectAutoStartLaunch(os.Args)
	a.logInfo("自启动模式: %v", a.isAutoStartLaunch)

	// 加载配置
	a.logInfo("开始加载配置文件")
	cfg := a.configManager.Load(a.isAutoStartLaunch)
	if normalizedLight, changed := normalizeLightStripConfig(cfg.LightStrip); changed {
		cfg.LightStrip = normalizedLight
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存灯带默认配置失败: %v", err)
		}
	}
	if normalizeHotkeyConfig(&cfg) {
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存快捷键默认配置失败: %v", err)
		}
	}
	if curveprofiles.NormalizeConfig(&cfg) {
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存温控曲线方案默认配置失败: %v", err)
		}
	}
	syncChanged := syncSmartControlOffsetsForActiveProfile(&cfg)
	normalizedSmart, smartChanged := smartcontrol.NormalizeConfig(cfg.SmartControl, cfg.FanCurve, cfg.DebugMode)
	if smartChanged {
		cfg.SmartControl = normalizedSmart
	}
	storeSmartControlOffsetsForActiveProfile(&cfg)
	if syncChanged || smartChanged {
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存智能控温默认配置失败: %v", err)
		}
	}
	if normalizeManualGearMemoryConfig(&cfg) {
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存挡位记忆默认配置失败: %v", err)
		}
	}
	if types.NormalizeManualGearRPM(&cfg) {
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存挡位转速默认配置失败: %v", err)
		}
	}
	if normalizeFanFeatureConfig(&cfg) {
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存风扇增强功能默认配置失败: %v", err)
		}
	}
	if a.applyCachedLegionFnQSupport(&cfg) {
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("保存 Lenovo Legion Fn+Q 缓存配置失败: %v", err)
		}
	}
	a.syncManualGearLevelMemory(cfg)
	// 托盘与通知的语言要在 IPC 和托盘启动前定好：开机自启时 GUI 往往还没打开。
	a.initUILanguage(cfg.UILanguage)
	if a.rtssPublisher != nil {
		a.rtssPublisher.Configure(cfg.RTSS.Enabled, time.Duration(cfg.RTSS.UpdateIntervalMS)*time.Millisecond)
		a.rtssPublisher.SetPosition(cfg.RTSS.PositionMode, cfg.RTSS.PositionX, cfg.RTSS.PositionY)
	}
	a.logInfo("配置加载完成，配置路径: %s", cfg.ConfigPath)

	// 同步调试模式配置
	if cfg.DebugMode {
		a.debugMode = true
		if a.logger != nil {
			a.logger.SetDebugMode(true)
		}
		a.logInfo("从配置文件同步调试模式: 启用")
	}
	a.deviceManager.SetDebugCapture(cfg.DebugMode)

	// 旧版本创建的自启动任务继承了"电池供电时不启动/满 72 小时后终止"两个默认值，
	// 先就地升级，再同步开关状态。
	if upgraded, err := a.autostartManager.EnsureAutoStartTaskHealthy(); err != nil {
		a.logError("升级自启动任务定义失败: %v", err)
	} else if upgraded {
		a.logInfo("已升级自启动任务定义")
	}

	// 飞智空间站兼容：开关打开时补齐新出现的散热器设备节点（重新配对/换设备会产生新节点）。
	a.ensureFlydigiCompat("startup")

	// 检查并同步Windows自启动状态
	a.logInfo("检查Windows自启动状态")
	actualAutoStart := a.autostartManager.CheckWindowsAutoStart()
	if actualAutoStart != cfg.WindowsAutoStart {
		cfg.WindowsAutoStart = actualAutoStart
		a.configManager.Set(cfg)
		if err := a.configManager.Save(); err != nil {
			a.logError("同步Windows自启动状态时保存配置失败: %v", err)
		} else {
			a.logInfo("已同步Windows自启动状态: %v", actualAutoStart)
		}
	}

	// 初始化HID
	a.logInfo("初始化HID库")
	if err := a.deviceManager.Init(); err != nil {
		a.logError("初始化HID库失败: %v", err)
		return err
	}
	a.logInfo("HID库初始化成功")

	// 设置设备回调
	a.deviceManager.SetCallbacks(a.onFanDataUpdate, a.onDeviceDisconnect)
	// 恢复上次成功连接的传输方式，避免重启后自动重连误触发仅用于 BS1 的 BLE 扫描。
	a.deviceManager.SeedLastTransport(cfg.LastDeviceTransport)

	// 启动 IPC 服务器
	a.logInfo("启动 IPC 服务器")
	a.ipcServer = ipc.NewServer(a.handleIPCRequest, a.logger)
	if err := a.ipcServer.Start(); err != nil {
		a.logError("启动 IPC 服务器失败: %v", err)
		return err
	}
	if !a.legionFnQSupportChecked.Load() {
		a.startLegionFnQSupportDetection()
	}

	// 初始化系统托盘
	a.logInfo("开始初始化系统托盘")
	a.initSystemTray()
	a.applyHotkeyBindings(cfg)
	a.applyPluginConfig(cfg)

	// 注册系统睡眠/唤醒通知：睡眠前主动断开设备/桥接，唤醒后恢复，避免唤醒崩溃。
	if stop, err := powernotify.RegisterSuspendResumeNotifications(a.onSystemSuspend, a.onSystemResume); err != nil {
		a.logError("注册系统电源通知失败（将退化为基于时间间隔的唤醒检测）: %v", err)
	} else {
		a.powerNotifyStop = stop
		a.logInfo("已注册系统睡眠/唤醒通知")
	}
	if stop, err := powernotify.RegisterHIDInterfaceArrivalNotifications(
		[]powernotify.HIDDeviceID{
			// BS2 / BS3 系列（VID 0x37D7）
			{VendorID: device.VendorID, ProductID: device.ProductIDBS2PRO},
			{VendorID: device.VendorID, ProductID: device.ProductIDBS3},
			{VendorID: device.VendorID, ProductID: device.ProductIDBS3PRO},
			{VendorID: device.VendorID, ProductID: device.ProductIDBS2},
			// BS1 用独立的 VID/PID。不登记的话，BS1 插上线时收不到到达通知，
			// 而健康检查又因为“通知已注册”放慢轮询，结果是只能手动点连接。
			{VendorID: device.BS1HIDVendorID, ProductID: device.BS1HIDProductID},
		},
		a.onSupportedHIDArrival,
	); err != nil {
		a.logDebug("注册 HID 接口到达通知失败，将使用周期性重试兜底: %v", err)
	} else {
		a.hidArrivalNotifyStop = stop
		a.hidArrivalNotifyActive.Store(true)
		a.logInfo("已注册飞智 HID 设备接口到达通知")
	}

	// 注册关机/注销通知。BS2/BS3 系列不会因为主机停止发命令而停转（实测），
	// 所以必须在系统断电前主动下发一次 0 转速；BS1 不支持智能启停，
	// 关机时不做任何设备操作（见 handleSystemShutdown）。
	startSessionEndWatcher(a.handleSystemShutdown, a.handleShutdownCancelled)
	a.logInfo("已注册系统关机通知")

	// 启动健康监控。
	//
	// 这里不再受 cfg.GuiMonitoring 开关控制：该开关名义上只关"GUI 监控"，
	// 但健康循环同时承担设备断线重连兜底、温控循环自愈、托盘健康检查，以及
	// 唤醒通知丢失时基于时间间隔的唤醒检测。一旦关掉，若挂起通知已生效而唤醒
	// 通知未送达，核心会停在"已挂起"状态永久僵死——温控循环自己不会重启，
	// 也没有任何其它路径能恢复。自愈必须无条件运行。
	a.logInfo("启动健康监控")
	a.safeGo("startHealthMonitoring", func() {
		a.startHealthMonitoring()
	})

	a.logInfo("=== THRM 核心服务启动完成 ===")
	// 核心重启同样会在曲线上留下一段空窗，标出来才能和"系统休眠"区分开。
	a.recordTimelineEvent(types.TimelineEventTypeMode, types.TimelineKeyCoreStarted)

	// 软件启动后立即开始温度监控（与智能控温开关解耦）
	a.safeGo("startTemperatureMonitoring@Start", func() {
		a.startTemperatureMonitoring()
	})

	// 尝试连接设备
	a.safeGo("delayedConnectDevice", func() {
		if a.isAutoStartLaunch {
			// 自启动时等待更长时间，让设备固件有足够时间完成初始化
			a.logInfo("自启动模式：等待设备初始化（3秒）")
			time.Sleep(3 * time.Second)
		} else {
			time.Sleep(1 * time.Second)
		}
		a.ConnectDevice()
	})

	return nil
}

// Stop 停止核心服务
func (a *CoreApp) Stop() {
	if a == nil {
		return
	}
	if !a.stopping.CompareAndSwap(false, true) {
		a.logDebug("核心服务停止流程已在执行，忽略重复请求")
		return
	}

	a.logInfo("核心服务正在停止...")
	defer func() {
		if a.logger != nil {
			a.logger.Close()
		}
	}()

	if a.powerNotifyStop != nil {
		a.safeRun("power-notify-unregister", a.powerNotifyStop)
		a.powerNotifyStop = nil
	}
	if a.hidArrivalNotifyStop != nil {
		a.safeRun("hid-arrival-notify-unregister", a.hidArrivalNotifyStop)
		a.hidArrivalNotifyStop = nil
	}
	if done := a.stopTemperatureMonitoring(); done != nil {
		select {
		case <-done:
		case <-time.After(12 * time.Second):
			a.logError("等待温度监控停止超时，继续执行退出流程")
		}
	}
	// 历史记录攒够一批才落盘，退出前补写一次，否则每次关机/重启都会丢掉最后一段采样。
	a.flushTemperatureHistory("shutdown")
	// 控温循环退出时已保存学习偏移；等待超时的情况下在这里兜底。
	a.saveLearnedOffsetsIfDirty("shutdown")
	if a.hotkeyManager != nil {
		a.hotkeyManager.Stop()
	}
	if a.pluginManager != nil {
		a.pluginManager.StopAll()
	}

	// 停止所有监控
	a.DisconnectDevice()
	if a.rtssPublisher != nil {
		a.rtssPublisher.Close()
	}

	// 停止桥接程序
	a.bridgeManager.Stop()

	// 停止 IPC 服务器
	if a.ipcServer != nil {
		a.ipcServer.Stop()
	}

	// 停止托盘
	a.trayManager.Quit()

	// 清理资源
	a.cleanup()

	a.logInfo("核心服务已停止")
}

func (a *CoreApp) flushTemperatureHistory(reason string) {
	if a.tempHistory == nil {
		return
	}
	if err := a.tempHistory.Flush(); err != nil {
		a.logError("温度历史落盘失败[%s]: %v", reason, err)
	}
}

// initSystemTray 初始化系统托盘
func (a *CoreApp) initSystemTray() {
	a.trayManager.SetCallbacks(
		a.onShowWindowRequest,
		a.onQuitRequest,
		a.toggleAutoControlFromTray,
		func(profileID string) string {
			profile, err := a.SetActiveFanCurveProfile(profileID)
			if err != nil {
				a.logError("托盘设置温控曲线失败: %v", err)
				return ""
			}
			return profile.Name
		},
		func() ([]tray.CurveOption, string) {
			cfg := a.trayConfigView()
			options := make([]tray.CurveOption, 0, len(cfg.FanCurveProfiles))
			for _, p := range cfg.FanCurveProfiles {
				if p.ID == "" {
					continue
				}
				options = append(options, tray.CurveOption{ID: p.ID, Name: curveDisplayName(p.ID, p.Name)})
			}
			return options, cfg.ActiveFanCurveProfileID
		},
		func() tray.Status {
			// 先取设备侧数据，再拿 a.mutex。
			//
			// GetCurrentFanData 内部要设备层的 m.mutex，而灯效下发会持有那把锁
			// 长达数秒（19 帧逐条往返）。如果在 a.mutex 里取，就构成
			// a.mutex → m.mutex 的反向顺序，与灯效路径（m.mutex → 末尾的 a.mutex）
			// 互锁：设备读循环拿不到 a.mutex → ACK 读不出来 → 灯效命令全部超时。
			fanData := a.deviceManager.GetCurrentFanData()

			a.mutex.RLock()
			defer a.mutex.RUnlock()
			cfg := a.trayConfigView()
			var currentRPM uint16
			if fanData != nil {
				currentRPM = fanData.CurrentRPM
			}
			curveOptions := make([]tray.CurveOption, 0, len(cfg.FanCurveProfiles))
			for _, p := range cfg.FanCurveProfiles {
				if p.ID == "" {
					continue
				}
				curveOptions = append(curveOptions, tray.CurveOption{ID: p.ID, Name: curveDisplayName(p.ID, p.Name)})
			}

			return tray.Status{
				Connected: a.isConnected,
				CPUTemp:   a.currentTemp.CPUTemp,
				GPUTemp:   a.currentTemp.GPUTemp,
				// 功耗读不到时这里就是 0，托盘据此隐藏对应条目。
				// 用户关掉 GPU 监测时桥接根本不会读 GPU，GPUTemp/GPUPower 都是 0，
				// 但那是"没读"而不是"读不到"，所以把开关状态一并传过去。
				CPUPower:              a.currentTemp.CPUPower,
				GPUPower:              a.currentTemp.GPUPower,
				GPUMonitoringDisabled: cfg.DisableGpuMonitoring,
				CurrentRPM:            currentRPM,
				AutoControlState:      cfg.AutoControl,
				ActiveCurveProfileID:  cfg.ActiveFanCurveProfileID,
				CurveProfiles:         curveOptions,
			}
		},
	)
	// 自启动场景下延时注册托盘：等待任务栏通知区域稳定后再注册，避免开机快速启动时图标丢失。
	a.trayManager.SetAutoStartLaunch(a.isAutoStartLaunch)
	// 用户可能已经在设置里关掉了托盘：先定好可见性再启动，避免图标闪现一下又被移除。
	a.applyTrayVisibility(a.configManager.Get())
	a.trayManager.Init()
}

// applyTrayVisibility 按配置同步系统托盘图标的可见性。
func (a *CoreApp) applyTrayVisibility(cfg types.AppConfig) {
	if a.trayManager == nil {
		return
	}
	a.trayManager.SetEnabled(!cfg.DisableSystemTray)
}

// cleanup 清理资源
func (a *CoreApp) cleanup() {
	a.stopHealthMonitoring(5 * time.Second)

	if a.logger != nil {
		a.logger.Info("核心服务正在退出，清理资源")
	}
}

// 日志辅助方法
func (a *CoreApp) logInfo(format string, v ...any) {
	if a.logger != nil {
		logger.Wrapped(a.logger).Info(format, v...)
	}
}

func (a *CoreApp) logError(format string, v ...any) {
	if a.logger != nil {
		logger.Wrapped(a.logger).Error(format, v...)
	}
}

func (a *CoreApp) logDebug(format string, v ...any) {
	if a.logger != nil {
		logger.Wrapped(a.logger).Debug(format, v...)
	}
}

func (a *CoreApp) safeGo(name string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				CapturePanic(a, "goroutine:"+name, r)
			}
		}()

		fn()
	}()
}

// QuitChan exposes the internal quit signal for the thin cmd/core entrypoint.
func (a *CoreApp) QuitChan() <-chan bool {
	return a.quitChan
}

// LogInfo keeps logging available to the thin cmd/core entrypoint without exposing internals.
func (a *CoreApp) LogInfo(format string, v ...any) {
	a.logInfo(format, v...)
}
