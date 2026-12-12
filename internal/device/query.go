package device

import (
	"fmt"
	"slices"
	"time"

	"github.com/TIANLI0/THRM/internal/deviceproto"
	"github.com/TIANLI0/THRM/internal/types"
)

var hidDetailedQueryCommands = []byte{
	deviceproto.CmdQueryFirmwareVersion,
	deviceproto.CmdQueryConfigState,
	deviceproto.CmdQueryDeviceID,
	deviceproto.CmdQueryControllerCapability,
	deviceproto.CmdQueryRuntimeProfile,
	deviceproto.CmdQueryIdentityBlock,
	deviceproto.CmdQueryRPMState,
	deviceproto.CmdQueryGearRPMTable,
	deviceproto.CmdQueryWorkMode,
}

var proDetailedQueryCommands = slices.Concat(hidDetailedQueryCommands, []byte{deviceproto.CmdRGBStatus})

const (
	firmwareVersionQueryAttempts = 3
	firmwareVersionRetryDelay    = 80 * time.Millisecond
)

var basicDeviceSettingsQueryCommands = []byte{
	deviceproto.CmdQueryGearRPMTable,
	deviceproto.CmdQueryWorkMode,
}

var bs1DeviceSettingsQueryCommands = slices.Concat(basicDeviceSettingsQueryCommands, []byte{deviceproto.CmdRGBStatus})

/* ── 控制器能力档位（0x07）──

固件用它决定"这条挡位选择命令到底要不要真的换挡"，而且 0x08 与 0x26 的规则并不
一样。两条分支都在写完之后照常回 ACK=1，所以主机光看 ACK 判断不出挡位有没有生效。

	0x08  档位 1 时拒绝挡位 4；其它档位全部放行
	0x26  档位 1 只放行挡位 1..2；档位 2 放行 1..3；其它档位全部放行
*/

// MaxGearForFixedGearCommand 返回 0x08 会真正选中的最高挡位。
func MaxGearForFixedGearCommand(tier int) int {
	if tier == 1 {
		return 3
	}
	return 4
}

// MaxGearForGearRPMCommand 返回 0x26 会真正选中的最高挡位。
func MaxGearForGearRPMCommand(tier int) int {
	switch tier {
	case 1:
		return 2
	case 2:
		return 3
	default:
		return 4
	}
}

// noteControllerTier 缓存 0x07 读回的能力档位，供挡位命令在下发前自检。
func (m *Manager) noteControllerTier(tier int) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.controllerTier = tier
	m.hasControllerTier = true
}

// controllerTierLocked 返回已知的能力档位。第二个返回值为 false 表示尚未读取过，
// 此时不做下发前拦截，仍由 0xEF 状态确认兜底。
func (m *Manager) controllerTierLocked() (int, bool) {
	return m.controllerTier, m.hasControllerTier
}

// ManualGearLimit is shared by the hotkey, UI and command validation.
// The standard BS3 can acknowledge a fourth slot write without switching
// to that gear, even if the capability query did not return a lower limit.
func (m *Manager) ManualGearLimit() int {
	m.mutex.RLock()
	defer m.mutex.RUnlock()
	return m.manualGearLimitLocked()
}

func (m *Manager) manualGearLimitLocked() int {
	if m.deviceType == types.DeviceTypeBLE {
		return gearRPMSlotCount
	}
	limit := gearRPMSlotCount
	if m.productID == ProductIDBS3 {
		limit = 3
	}
	if tier, known := m.controllerTierLocked(); known {
		limit = min(limit, MaxGearForGearRPMCommand(tier))
	}
	return limit
}

// All four supported HID models expose detailed firmware readback. Optional
// peripherals such as the RGB strip have their own capability checks.
func supportsDetailedFirmwareProtocol(productID uint16) bool {
	switch productID {
	case ProductIDBS2, ProductIDBS2PRO, ProductIDBS3, ProductIDBS3PRO:
		return true
	default:
		return false
	}
}

func hidSettingsQueryCommands(productID uint16) []byte {
	if hasHIDLightStrip(productID) {
		return proDetailedQueryCommands
	}
	if supportsDetailedFirmwareProtocol(productID) {
		return hidDetailedQueryCommands
	}
	return basicDeviceSettingsQueryCommands
}

func (m *Manager) QueryDeviceSettings() (types.DeviceSettings, error) {
	if m.GetDeviceType() == types.DeviceTypeBLE {
		return m.bleManager.QueryDeviceSettings()
	}
	m.queryMutex.Lock()
	defer m.queryMutex.Unlock()
	wasCapturing := m.debugCapture.Swap(true)
	defer m.debugCapture.Store(wasCapturing)
	// 详细读取要连发十条查询并逐条等响应，按空闲轮询间隔会拖到数秒。
	defer m.beginTransaction()()

	settings := types.DeviceSettings{
		Available: false,
		Source:    types.DeviceTypeHID,
		ReadAt:    time.Now().Format("2006-01-02 15:04:05"),
		Model:     m.GetModelName(),
	}
	if cpuModel, source := deviceCPUModelFromKnownFirmware(m.GetProductID()); cpuModel != "" {
		settings.DeviceCPUModel = cpuModel
		settings.DeviceCPUModelSource = source
	}
	m.applyHIDDescriptorInfo(&settings)

	m.mutex.RLock()
	connected := m.isConnected && m.device != nil
	m.mutex.RUnlock()
	if !connected {
		return settings, fmt.Errorf("device is not connected")
	}

	var lastErr error
	productID := m.GetProductID()
	commands := hidSettingsQueryCommands(productID)
	if !supportsDetailedFirmwareProtocol(productID) {
		settings.FirmwareReadStatus = "unsupported"
	}
	for _, cmd := range commands {
		attempts := 1
		if cmd == deviceproto.CmdQueryFirmwareVersion {
			attempts = firmwareVersionQueryAttempts
		}
		var commandErr error
		for attempt := 1; attempt <= attempts; attempt++ {
			frame, debugFrames, err := m.queryCommand(cmd)
			settings.RawFrames = append(settings.RawFrames, queryResponseFrames(cmd, debugFrames)...)
			if err == nil {
				err = applyDeviceSettingsFrame(&settings, frame)
			}
			if err == nil {
				commandErr = nil
				break
			}
			commandErr = err
			if attempt < attempts {
				time.Sleep(firmwareVersionRetryDelay)
			}
		}
		if commandErr != nil {
			lastErr = commandErr
			message := fmt.Sprintf("0x%02X: %v", cmd, commandErr)
			settings.ReadErrors = append(settings.ReadErrors, message)
			if cmd == deviceproto.CmdQueryFirmwareVersion {
				settings.FirmwareReadStatus = "failed"
				settings.FirmwareReadError = commandErr.Error()
			}
		} else if cmd == deviceproto.CmdQueryFirmwareVersion {
			settings.FirmwareReadStatus = "ready"
			settings.FirmwareReadError = ""
		}
	}
	applyCurrentStatus(&settings, m.GetCurrentFanData())

	// 0x45 是唯一能读回"设备侧灯效开关"的命令。用它播种缓存后，重连重放在设备
	// 本来就处于目标状态时可以完全跳过 0x46，省掉一次固件数据闪存擦写。
	if settings.RGBStateName == "on" || settings.RGBStateName == "off" {
		m.NoteRGBEnabledFromDevice(settings.RGBStateName == "on")
	}
	// 0x27 是唯一能读回"设备侧四个挡位槽当前转速"的命令。用它播种缓存后，
	// 重连重放在转速本来就一致时可以退回 0x08，省掉 0x26 那次固件闪存擦写。
	m.NoteGearRPMTableFromDevice(settings.GearRPMTable)
	if settings.ControllerCapabilityTier != nil {
		tier := *settings.ControllerCapabilityTier
		m.noteControllerTier(tier)
	}
	if settings.ControllerCapabilityTier != nil || productID == ProductIDBS3 {
		maxGear := m.ManualGearLimit()
		settings.MaxSelectableGear = &maxGear
	}

	settings.Available = settings.FirmwareVersion != "" || settings.DeviceIdentifier != "" || len(settings.GearRPMTable) > 0 || settings.QueriedWorkState != "" || settings.Status != nil
	if settings.Available && lastErr != nil {
		m.logWarn("设备详细信息部分读取失败: %v", lastErr)
		return settings, nil
	}
	return settings, lastErr
}

func deviceCPUModelFromKnownFirmware(productID uint16) (model, source string) {
	// The checked-in reverse-engineered image is specifically
	// CH591_For_BS2PRO_Ver0.0.3.5. HID/0x01 does not expose an MCU field, so do
	// not infer the BS3/BS3PRO MCU until its firmware image is verified too.
	if productID == ProductIDBS2PRO {
		return "WCH CH591", "firmware-image: CH591_For_BS2PRO_Ver0.0.3.5"
	}
	return "", ""
}

func (m *Manager) applyHIDDescriptorInfo(settings *types.DeviceSettings) {
	if settings == nil || m.GetDeviceType() != types.DeviceTypeHID {
		return
	}
	m.mutex.RLock()
	defer m.mutex.RUnlock()
	if !m.isConnected || m.device == nil {
		return
	}
	info, err := m.device.GetDeviceInfo()
	if err != nil || info == nil {
		return
	}
	settings.HIDManufacturer = info.MfrStr
	settings.HIDProduct = info.ProductStr
	settings.HIDSerialNumber = info.SerialNbr
	settings.HIDReleaseNumber = info.ReleaseNbr
	settings.HIDReleaseNumberHex = fmt.Sprintf("0x%04X", info.ReleaseNbr)
}

func (m *Manager) queryCommand(cmd byte) (deviceproto.Frame, []types.DeviceDebugFrame, error) {
	startSeq := m.currentDebugSeq()

	m.mutex.Lock()
	if !m.isConnected || m.device == nil {
		m.mutex.Unlock()
		return deviceproto.Frame{}, nil, fmt.Errorf("device is not connected")
	}
	waiter := m.responses.register(cmd)
	err := m.writeHIDFrameLocked(cmd, nil, hidControlReportLen)
	m.mutex.Unlock()
	if err != nil {
		m.responses.cancel(waiter)
		return deviceproto.Frame{}, nil, err
	}
	frame, err := waitForResponse(m.responses, waiter, deviceResponseTimeout)
	if err != nil {
		return deviceproto.Frame{}, m.debugFramesAfter(startSeq), err
	}
	return frame, m.debugFramesAfter(startSeq), nil
}

func (b *BLEManager) QueryDeviceSettings() (types.DeviceSettings, error) {
	b.queryMutex.Lock()
	defer b.queryMutex.Unlock()
	wasCapturing := b.debugCapture.Swap(true)
	defer b.debugCapture.Store(wasCapturing)
	settings := types.DeviceSettings{
		Available:          false,
		Source:             types.DeviceTypeBLE,
		ReadAt:             time.Now().Format("2006-01-02 15:04:05"),
		Model:              "BS1",
		FirmwareReadStatus: "unsupported",
	}

	if !b.IsConnected() {
		return settings, fmt.Errorf("BLE device is not connected")
	}

	var lastErr error
	for _, cmd := range bs1DeviceSettingsQueryCommands {
		frame, frames, err := b.queryCommand(cmd)
		if err != nil {
			lastErr = err
			settings.ReadErrors = append(settings.ReadErrors, fmt.Sprintf("0x%02X: %v", cmd, err))
			continue
		}
		frames = queryResponseFrames(cmd, frames)
		settings.RawFrames = append(settings.RawFrames, frames...)
		if err := applyDeviceSettingsFrame(&settings, frame); err != nil {
			lastErr = err
			settings.ReadErrors = append(settings.ReadErrors, fmt.Sprintf("0x%02X: %v", cmd, err))
		}
	}
	applyCurrentStatus(&settings, b.GetCurrentFanData())

	settings.Available = settings.FirmwareVersion != "" || settings.DeviceIdentifier != "" || len(settings.GearRPMTable) > 0 || settings.QueriedWorkState != "" || settings.Status != nil
	if settings.Available && lastErr != nil {
		b.logError("设备详细信息部分读取失败: %v", lastErr)
		return settings, nil
	}
	return settings, lastErr
}

// queryResponseFrames accepts only frames with the same protocol command as
// the query just sent. The old sequence-only approach also consumed unrelated
// status notifications and control responses generated by background control.
func queryResponseFrames(cmd byte, frames []types.DeviceDebugFrame) []types.DeviceDebugFrame {
	command := fmt.Sprintf("0x%02X", cmd)
	matched := make([]types.DeviceDebugFrame, 0, len(frames))
	for _, frame := range frames {
		if frame.Direction == "rx" && frame.ChecksumOK && frame.Command == command {
			matched = append(matched, frame)
		}
	}
	return matched
}

func (b *BLEManager) queryCommand(cmd byte) (deviceproto.Frame, []types.DeviceDebugFrame, error) {
	startSeq := b.currentDebugSeq()
	frame, err := b.sendBLECommandAndWait(cmd, nil, deviceResponseTimeout)
	if err != nil {
		return deviceproto.Frame{}, b.debugFramesAfter(startSeq), err
	}
	return frame, b.debugFramesAfter(startSeq), nil
}

func applyDeviceSettingsFrame(settings *types.DeviceSettings, frame deviceproto.Frame) error {
	if !frame.ChecksumOK {
		return fmt.Errorf("响应校验和错误")
	}
	decoded := deviceproto.DecodeFrame(frame)
	if decoded.Type == "" {
		return fmt.Errorf("无法解析命令 0x%02X 响应", frame.Command)
	}
	if frame.Command == deviceproto.CmdQueryFirmwareVersion && decoded.FirmwareVersion == "" {
		return fmt.Errorf("固件版本响应不完整，需要 4 字节，收到 %d 字节", len(frame.Payload))
	}
	applyDecodedDeviceSetting(settings, decoded)
	return nil
}

func applyDecodedDeviceSetting(settings *types.DeviceSettings, decoded deviceproto.DecodedFrame) {
	switch decoded.Type {
	case "firmwareVersion":
		settings.FirmwareVersion = decoded.FirmwareVersion
		settings.FirmwareVersionRaw = decoded.FirmwareVersionRaw
		settings.ThrmFirmwareVersion = decoded.ThrmFirmwareVersion
	case "deviceIdentifier":
		settings.DeviceIdentifier = decoded.DeviceIdentifier
	case "identityBlock":
		settings.IdentityMarker = decoded.IdentityMarker
		settings.IdentityHex = decoded.IdentityHex
		if settings.DeviceIdentifier == "" {
			settings.DeviceIdentifier = decoded.DeviceIdentifier
		}
	case "configState":
		settings.ConfigState = decoded.ConfigState
		settings.ConfigStateName = decoded.ConfigStateName
	case "controllerCapability":
		settings.ControllerCapabilityTier = decoded.ControllerCapabilityTier
	case "runtimeProfile":
		settings.RuntimeProfileRaw = decoded.RuntimeProfileRaw
	case "rpmState":
		settings.MeasuredRPM = decoded.MeasuredRPM
		settings.TargetRPM = decoded.RuntimeTargetRPM
	case "gearRpmTable":
		settings.GearRPMTable = make([]types.DeviceGearRPM, 0, len(decoded.GearTable))
		for _, item := range decoded.GearTable {
			settings.GearRPMTable = append(settings.GearRPMTable, types.DeviceGearRPM{
				Gear:  item.Gear,
				Label: item.Label,
				RPM:   item.RPM,
			})
		}
	case "queriedWorkState":
		// 0x25 is an enum with an ambiguous value 4. Keep it separate from
		// the 0xEF bit-field and never use it as authoritative live gear state.
		settings.QueriedWorkState = decoded.Mode
		settings.QueriedWorkStateName = decoded.ModeName
	case "rgbStatus":
		settings.RGBState = decoded.RGBState
		settings.RGBStateName = decoded.RGBName
	case "statusNotification":
		settings.Status = &types.DeviceStatusRead{
			GearSetting:        decoded.GearSetting,
			MaxGear:            decoded.MaxGear,
			Selected:           decoded.Selected,
			Mode:               decoded.Mode,
			ModeName:           decoded.ModeName,
			SmartStartStop:     decoded.SmartStartStop,
			SmartStartStopName: decoded.SmartStartStopName,
			CurrentRPM:         decoded.CurrentRPM,
			TargetRPM:          decoded.TargetRPM,
		}
	}
}

func applyCurrentStatus(settings *types.DeviceSettings, fanData *types.FanData) {
	if fanData == nil {
		return
	}
	// 0xEF is the authoritative live bit-field. It must not overwrite the
	// unrelated 0x25 enum stored in QueriedWorkState.
	settings.LiveModeFlags = fmt.Sprintf("0x%02X", fanData.CurrentMode)
	settings.LiveModeName = deviceproto.ModeName(fanData.CurrentMode)
	realtime := fanData.CurrentMode&0x01 == 1
	settings.RealtimeActive = &realtime
	// 优先用解析层归一化好的挡位：BS1 走 USB HID 时 0xEF 首字节是 ASCII 挡位码，
	// 按 BLE 的位域解会得到 0（"未知"）。
	selectedGear := fanData.SelectedGear
	if selectedGear == 0 {
		selectedGear = deviceproto.DecodeSelectedGear(fanData.GearSettings)
	}
	settings.SelectedGear = selectedGear
	settings.ActiveGear = settings.SelectedGear
	if realtime {
		settings.ActiveGear = 0
	}
	maxGear, selected := deviceproto.DecodeGearSetting(fanData.GearSettings)
	if name := deviceproto.GearCodeName(fanData.SelectedGear); name != "" {
		selected = name
		// HID 的挡位字节不带最大挡位信息（解析层留空），别把原始字节硬解成 "unknown(0x3)"。
		if fanData.MaxGear == "" {
			maxGear = ""
		}
	}
	smartCode, smartName := deviceproto.DecodeSmartStartStop(fanData.CurrentMode)
	settings.Status = &types.DeviceStatusRead{
		GearSetting:        fmt.Sprintf("0x%02X", fanData.GearSettings),
		MaxGear:            maxGear,
		Selected:           selected,
		Mode:               fmt.Sprintf("0x%02X", fanData.CurrentMode),
		ModeName:           deviceproto.ModeName(fanData.CurrentMode),
		SmartStartStop:     smartCode,
		SmartStartStopName: smartName,
		CurrentRPM:         int(fanData.CurrentRPM),
		TargetRPM:          int(fanData.TargetRPM),
	}
}
