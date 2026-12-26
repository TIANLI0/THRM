# THRM 更新日志

日常改动写入 `[Unreleased]`。正式发布前将其改为 `## [版本号] - YYYY-MM-DD`，再在顶部留一个新的 `## [Unreleased]`。分组使用三级标题。详见 [发布说明](README.md#更新日志与发布)。

## [Unreleased]

### 修复与改进

- 修复 Windows 下部分笔记本显卡功耗超过 250 W 后，实时读数消失、历史曲线掉到零的问题。255～260 W 的持续负载现在会正常记录，独显唤醒时误报的 593 W 仍会被过滤。[#70](https://github.com/TIANLI0/THRM/issues/70)
- 在「关于」的赞助弹窗中，可以通过 Fourthwall 使用 PayPal 或银行卡赞助开发者。支付宝和微信收款码继续保留。
- 桌面框架和前端运行时同步升级至 Wails 3.2.0 正式版，并更新温度采集、快捷键和界面相关依赖。

### Fixes and improvements

- Fixed missing live readings and gaps in power history when some laptop GPUs drew over 250 W on Windows. THRM now records sustained 255–260 W loads while still filtering spurious 593 W readings on wake. [#70](https://github.com/TIANLI0/THRM/issues/70)
- The About panel now supports sponsorships through Fourthwall using PayPal or a bank card. Alipay and WeChat Pay QR codes remain available.
- Updated the desktop framework and frontend runtime to Wails 3.2.0 stable, along with dependencies for sensor monitoring, hotkeys and the UI.

## [3.11.0] - 2026-12-19

### 自适应学习，减少风扇频繁变速

在「风扇曲线」中开启「智能变频」和「自适应学习」即可。日常使用时，THRM 会根据外置散热器的实际降温效果调整转速，无需专门跑压力测试或校准噪音。

- 温度持续上升时，风扇会更快提速。负载回落后，风扇会逐步减速，给机身留出散热时间。遇到明显高温时，THRM 会直接参考实测温度。
- 风扇达到目标转速后，THRM 至少等待 12 秒，再连续观察至少 24 秒。温度尚未稳定、负载突变或转速反馈丢失时，暂停学习。
- 各曲线方案分别保存学习结果，可在「学习偏好与记录」中查看或重置。编辑曲线后，只有改过的点需要重新学习。切换到手动挡位时，学习会暂停。

### 设备与控制

- 散热器意外断开后，THRM 会清除过期转速，提示检查电源和连接，并尝试重连。#63
- 如果自定义转速阻止了智能变频，首页和托盘都会提示先关闭自定义转速。即使 Windows 通知静音，也能看到托盘提示。#64
- BS3 普通版的快捷键只在静音、标准、强劲三挡间循环。用机身按键换挡后，快捷键会从设备上报的实际挡位继续切换。#68
- BS2、BS3 普通版会跳过不支持的灯带指令，减少蓝牙通信超时和反复重连。#66
- 电脑睡眠或关机时，THRM 不再向 BS1 发送停转和关灯指令。如需停转和关灯，请手动关闭散热器。感谢 @hao7259 的贡献。#67

### Adaptive learning for steadier fan speeds

Enable Smart control and Adaptive learning under Fan curve. THRM learns how your external cooler affects laptop temperatures during everyday use. No stress test or noise calibration is required.

- The fan ramps up faster during sustained temperature rises and slows down gradually as the laptop sheds residual heat. High readings affect fan control immediately.
- Once the fan reaches its target speed, THRM waits at least 12 seconds and then monitors conditions for at least another 24 seconds. Learning pauses if temperatures are unstable, the load changes abruptly or RPM feedback is lost.
- Each curve profile keeps its own adjustments. Review or reset them under Preferences and learned offsets. Only edited points need to be learned again. Switching to manual mode pauses learning.

### Devices and controls

- After an unexpected disconnect, THRM clears stale RPM readings, prompts you to check power and connectivity, and tries to reconnect.
- When a custom fan speed prevents Smart control from starting, both the home screen and the tray explain how to switch modes. Tray feedback remains visible when Windows notifications are muted.
- On the standard BS3, the hotkey cycles through the three supported gears. After a hardware button press, cycling continues from the gear reported by the device.
- Standard BS2 and BS3 models skip unsupported lighting commands to reduce Bluetooth timeouts and repeated reconnects.
- When the computer sleeps or shuts down, THRM no longer sends fan-stop or lights-off commands to BS1. Turn the cooler off manually if needed.

### 运行环境 / Runtime

桌面框架与前端运行时已同步更新至 Wails 3.2.0-nightly.20261205。

The desktop framework and frontend runtime now both use Wails 3.2.0-nightly.20261205.

## [3.10.0] - 2026-12-07

### 更新亮点 / Highlights

- THRM 新增俄语界面，托盘菜单、快捷键通知与 Windows 安装器的应用选项和协议也提供俄语。感谢 [@AceAsket](https://github.com/TIANLI0/THRM/pull/65)。
  Russian is now available in the app, tray menus, hotkey notifications, and the Windows installer's app options and license.
- 新增实验性 macOS 13+ 通用构建，支持 Apple Silicon 和 Intel。此版本采用临时签名，未经 Apple 公证。
  The experimental macOS 13+ build supports Apple Silicon and Intel. The app is ad-hoc signed and has not been notarized by Apple.
- Linux 诊断包现在包含 hidraw 设备快照，方便排查散热器识别和权限问题。仓库也新增了社区维护的 Nix Flake 和 NixOS 模块。 [Nix 打包说明](https://github.com/TIANLI0/THRM/blob/v3.10.0/nix/README.md)
  Linux diagnostic bundles now include a hidraw device snapshot. The repository also provides a community-maintained Nix flake and NixOS module.

### 修复与改进 / Fixes and Improvements

- 切换语言时，内置默认曲线会更新显示名称，自定义曲线保留原名。翻译后的错误提示保留请求名、超时时间、驱动路径和签名者信息，核心服务恢复提示会显示当前平台的可执行文件名。
  The built-in default curve follows the selected language. Custom names stay as entered. Translated errors retain diagnostic details, and Core recovery guidance names the correct executable for the platform.
- Windows 混合显卡模式下，温度桥接会跳过处于 D3 休眠状态的 NVIDIA 独显，避免轮询将其唤醒。核心服务重启时会等待旧命名管道释放。
  On Windows hybrid-GPU systems, temperature polling skips NVIDIA GPUs in D3 sleep. Core also waits for the previous named pipe to close on restart.
- Windows 自动更新在启动安装器前校验数字签名和发布者。固件刷写增加了下载来源、哈希和镜像大小检查。
  Windows updates check the installer signature and publisher before launch. Firmware flashing adds source, hash, and image-size checks.

[查看自 v3.9.0 以来的全部改动 / Full changelog](https://github.com/TIANLI0/THRM/compare/v3.9.0...v3.10.0)
