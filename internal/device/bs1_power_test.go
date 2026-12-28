package device

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/TIANLI0/THRM/internal/deviceproto"
	"github.com/TIANLI0/THRM/internal/types"
)

// newFakeBS1PowerManager 造一个已连接 BS1 的 Manager，写入替身按命令应答
// 只读查询与灯效 ACK，并记录全部发出帧；failCmd 指定要失败的控制命令。
func newFakeBS1PowerManager(t *testing.T, fanData *types.FanData, failCmd byte) (*Manager, *[][]byte) {
	t.Helper()
	m := NewManager(nil)
	m.isConnected = true
	m.deviceType = types.DeviceTypeBLE
	m.bleManager.isConnected = true
	if fanData != nil {
		m.bleManager.currentFanData = fanData
		m.bleManager.currentFanDataAt = time.Now()
		m.noteBS1FanData(fanData)
	}
	sent := &[][]byte{}
	m.bleManager.writeFrame = func(raw []byte) error {
		*sent = append(*sent, bytes.Clone(raw))
		frame, ok := deviceproto.ParseFrame(raw)
		if !ok {
			return errors.New("bad frame")
		}
		if failCmd != 0 && frame.Command == failCmd {
			return errors.New("injected failure")
		}
		switch frame.Command {
		case deviceproto.CmdQueryWorkMode:
			m.bleManager.responses.deliver(deviceproto.Frame{
				Command: frame.Command, Payload: []byte{0x05}, ChecksumOK: true,
			})
		case deviceproto.CmdRGBStatus:
			m.bleManager.responses.deliver(deviceproto.Frame{
				Command: frame.Command, Payload: []byte{0x01}, ChecksumOK: true,
			})
		case deviceproto.CmdRGBEnable:
			m.bleManager.responses.deliver(deviceproto.Frame{
				Command: frame.Command, Payload: []byte{0x01}, ChecksumOK: true,
			})
		}
		return nil
	}
	return m, sent
}

func sentCommands(t *testing.T, sent *[][]byte) []byte {
	t.Helper()
	return commandBytes(t, *sent)
}

func TestClassifyBS1PowerState(t *testing.T) {
	cases := []struct {
		name string
		data *types.FanData
		want bs1PowerStateValue
	}{
		{"无状态帧未知", nil, bs1PowerUnknown},
		{"目标大于零开机", &types.FanData{CurrentRPM: 0, TargetRPM: 1300, CurrentMode: 0x09}, bs1PowerOn},
		{"当前目标都零关机", &types.FanData{CurrentRPM: 0, TargetRPM: 0, CurrentMode: 0x09}, bs1PowerOff},
		{"挡位模式在转开机", &types.FanData{CurrentRPM: 1300, TargetRPM: 0, CurrentMode: 0x02}, bs1PowerOn},
		{"实时停转过渡未知", &types.FanData{CurrentRPM: 900, TargetRPM: 0, CurrentMode: 0x09}, bs1PowerUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyBS1PowerState(tc.data); got != tc.want {
				t.Fatalf("classify = %v, want %v", got, tc.want)
			}
		})
	}
}

// 识别不了（无新鲜状态帧）时开关不发任何命令，自动路径也被门控。
func TestBS1SetDevicePowerUnknownSendsNothing(t *testing.T) {
	m, sent := newFakeBS1PowerManager(t, nil, 0)
	if m.SetDevicePower(false) {
		t.Fatal("未知状态关机不应成功")
	}
	if m.SetDevicePower(true) {
		t.Fatal("未知状态开机不应成功")
	}
	if len(*sent) != 0 {
		t.Fatalf("未知状态发出了 %d 帧: %x", len(*sent), sentCommands(t, sent))
	}
	if m.AutomaticControlAllowed() {
		t.Fatal("未知状态自动控温应被门控")
	}
}

// 只读查询无应答时同样识别不了：只发两条查询，不发控制命令。
func TestBS1SetDevicePowerNoQueryResponseSendsNoControl(t *testing.T) {
	m, sent := newFakeBS1PowerManager(t,
		&types.FanData{CurrentRPM: 1300, TargetRPM: 1300, CurrentMode: 0x09}, 0)
	m.bleManager.writeFrame = func(raw []byte) error {
		*sent = append(*sent, bytes.Clone(raw))
		return nil // 不应答，查询超时
	}
	if m.SetDevicePower(false) {
		t.Fatal("查询无应答时关机不应成功")
	}
	for _, cmd := range sentCommands(t, sent) {
		if cmd != deviceproto.CmdQueryWorkMode && cmd != deviceproto.CmdRGBStatus {
			t.Fatalf("识别失败后发出了控制命令 0x%02X", cmd)
		}
	}
	if m.BS1PowerState() != "unknown" {
		t.Fatalf("状态 = %s, want unknown", m.BS1PowerState())
	}
}

// 关机灯效步失败：标志回滚为开机，不发零转，下一次点击仍是重试关机。
func TestBS1PowerOffRGBFailureRollsBack(t *testing.T) {
	m, sent := newFakeBS1PowerManager(t,
		&types.FanData{CurrentRPM: 1300, TargetRPM: 1300, CurrentMode: 0x09},
		deviceproto.CmdRGBEnable)
	if m.SetDevicePower(false) {
		t.Fatal("关灯失败时关机不应报成功")
	}
	if m.BS1PowerState() != "on" {
		t.Fatalf("失败后状态 = %s, want on（回滚）", m.BS1PowerState())
	}
	if !m.AutomaticControlAllowed() {
		t.Fatal("回滚为开机后自动控温应恢复允许")
	}
	for _, cmd := range sentCommands(t, sent) {
		if cmd == deviceproto.CmdSetRealtimeRPM || cmd == deviceproto.CmdEnterRealtimeRPM {
			t.Fatalf("关灯失败后仍发出了零转命令 0x%02X", cmd)
		}
	}
}

// 关机成功：先关灯再零转，状态落关机，自动路径门控。
func TestBS1PowerOffSuccess(t *testing.T) {
	m, sent := newFakeBS1PowerManager(t,
		&types.FanData{CurrentRPM: 1300, TargetRPM: 1300, CurrentMode: 0x09}, 0)
	if !m.SetDevicePower(false) {
		t.Fatal("识别为开机时关机应成功")
	}
	if m.BS1PowerState() != "off" {
		t.Fatalf("状态 = %s, want off", m.BS1PowerState())
	}
	if m.AutomaticControlAllowed() {
		t.Fatal("软关机后自动控温应被门控")
	}
	want := []byte{
		deviceproto.CmdQueryWorkMode, deviceproto.CmdRGBStatus,
		deviceproto.CmdRGBEnable, deviceproto.CmdEnterRealtimeRPM, deviceproto.CmdSetRealtimeRPM,
	}
	if got := sentCommands(t, sent); !bytes.Equal(got, want) {
		t.Fatalf("关机命令序列 = %x, want %x", got, want)
	}
}

// 已识别为关机时重复关机不发控制命令（只读查询除外）。
func TestBS1PowerOffAlreadyOffSendsNoControl(t *testing.T) {
	m, sent := newFakeBS1PowerManager(t,
		&types.FanData{CurrentRPM: 0, TargetRPM: 0, CurrentMode: 0x09}, 0)
	if !m.SetDevicePower(false) {
		t.Fatal("已关机时关机应幂等成功")
	}
	for _, cmd := range sentCommands(t, sent) {
		if cmd != deviceproto.CmdQueryWorkMode && cmd != deviceproto.CmdRGBStatus {
			t.Fatalf("已关机仍发出了控制命令 0x%02X", cmd)
		}
	}
}

// 开机成功：先恢复灯效再一档，状态落开机。
func TestBS1PowerOnSuccess(t *testing.T) {
	m, sent := newFakeBS1PowerManager(t,
		&types.FanData{CurrentRPM: 0, TargetRPM: 0, CurrentMode: 0x09}, 0)
	// 识别查询会把灯效缓存播种为开，0x46 因此跳过；清掉缓存模拟灯已关。
	m.bleManager.writeFrame = func(raw []byte) error {
		*sent = append(*sent, bytes.Clone(raw))
		frame, _ := deviceproto.ParseFrame(raw)
		switch frame.Command {
		case deviceproto.CmdQueryWorkMode:
			m.bleManager.responses.deliver(deviceproto.Frame{Command: frame.Command, Payload: []byte{0x05}, ChecksumOK: true})
		case deviceproto.CmdRGBStatus:
			m.bleManager.responses.deliver(deviceproto.Frame{Command: frame.Command, Payload: []byte{0x00}, ChecksumOK: true})
		case deviceproto.CmdRGBEnable:
			m.bleManager.responses.deliver(deviceproto.Frame{Command: frame.Command, Payload: []byte{0x01}, ChecksumOK: true})
		}
		return nil
	}
	if !m.SetDevicePower(true) {
		t.Fatal("识别为关机时开机应成功")
	}
	if m.BS1PowerState() != "on" {
		t.Fatalf("状态 = %s, want on", m.BS1PowerState())
	}
	want := []byte{
		deviceproto.CmdQueryWorkMode, deviceproto.CmdRGBStatus,
		deviceproto.CmdRGBEnable, deviceproto.CmdSetFixedGear,
	}
	if got := sentCommands(t, sent); !bytes.Equal(got, want) {
		t.Fatalf("开机命令序列 = %x, want %x", got, want)
	}
}

// 开机挡位步失败：标志保持关机，不误报开机。
func TestBS1PowerOnGearFailureRollsBack(t *testing.T) {
	m, _ := newFakeBS1PowerManager(t,
		&types.FanData{CurrentRPM: 0, TargetRPM: 0, CurrentMode: 0x09},
		deviceproto.CmdSetFixedGear)
	if m.SetDevicePower(true) {
		t.Fatal("一档失败时开机不应报成功")
	}
	if m.BS1PowerState() != "off" {
		t.Fatalf("失败后状态 = %s, want off（回滚）", m.BS1PowerState())
	}
	if m.AutomaticControlAllowed() {
		t.Fatal("回滚为关机后自动控温应保持门控")
	}
}
