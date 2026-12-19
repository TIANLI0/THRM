# THRM 更新日志

日常改动写入 `[Unreleased]`。正式发布前将其改为 `## [版本号] - YYYY-MM-DD`，再在顶部留一个新的 `## [Unreleased]`。分组使用三级标题。详见 [发布说明](README.md#更新日志与发布)。

## [Unreleased]

### 更新亮点 / Highlights

在「风扇曲线」中打开「智能变频」，保持「自适应学习」开启即可。日常使用无需跑压力测试、测噪音或定期重置。切到手动挡位后，学习会暂停。

- **减少频繁调速。** 持续升温时加快响应，负载回落后逐渐减速，给机身留出散热时间。明显高温会直接参与调速。
- **等散热效果稳定再学习。** 外置风扇达到目标转速后，至少等待 12 秒，再连续观察至少 24 秒。温度仍在变化、负载突变或转速反馈失效时，暂不更新曲线。
- **各方案独立学习。** 在「学习偏好与记录」中可查看和重置当前方案的调整。手动编辑曲线时，改过的点会从新设定值开始学习，其他点保留原有结果。

Open **Fan curve**, turn on **Smart control** and leave **Adaptive learning** enabled. No stress tests, noise measurements or periodic resets are required. Learning pauses in manual mode.

- **Fewer speed changes.** The fan responds faster to sustained temperature rises and slows gradually as the laptop sheds residual heat. High temperatures are taken into account immediately.
- **Time for cooling to take effect.** Once the external fan reaches its target speed, THRM waits at least 12 seconds and then observes at least 24 seconds of readings. Learning pauses if the temperature drifts, the load changes abruptly or RPM feedback is lost.
- **Separate results for each profile.** Review or reset the current profile under **Preferences and learned offsets**. Edited curve points start learning from their new values. Other points keep their adjustments.

### 修复与改进 / Fixes and Improvements

- 散热器意外断开时会清除过期转速、提示检查连接并尝试重连。 / THRM clears stale RPM readings, prompts you to check the connection and tries to reconnect after an unexpected disconnect.
- 智能变频无法开启时，界面和托盘都会显示原因，即使系统通知已静音。 / The app and tray explain why smart control could not start, even when notifications are muted.
- 手动调挡遵守设备支持的范围，使用硬件按键换挡后会同步显示。 / Manual gear changes respect device limits and the app tracks changes made with hardware buttons.
- BS1 关机或睡眠时不再发送停转或关灯命令。BS2 和 BS3 会跳过不支持的灯光指令。 / THRM no longer sends fan-stop or lights-off commands to BS1 during shutdown or sleep. It skips unsupported lighting commands on BS2 and BS3.
- 桌面框架和前端运行时已同步更新至 Wails 3.2.0-nightly.20261205。 / The desktop framework and frontend runtime now use Wails 3.2.0-nightly.20261205.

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
