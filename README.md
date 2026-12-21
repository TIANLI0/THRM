<div align="center">

<img src="docs/assets/thrm-poster-light.png" alt="THRM" width="960">

# THRM

**飞智 BS 系列笔记本压风散热器的第三方控制中心**

*A lightweight, open-source desktop controller for Flydigi BS-series laptop coolers.*

[![Release](https://img.shields.io/github/v/release/TIANLI0/THRM?include_prereleases\&sort=semver\&label=release)](https://github.com/TIANLI0/THRM/releases)
[![Downloads](https://img.shields.io/github/downloads/TIANLI0/THRM/total?label=downloads)](https://github.com/TIANLI0/THRM/releases)
[![Build](https://github.com/TIANLI0/THRM/actions/workflows/build-and-release.yml/badge.svg)](https://github.com/TIANLI0/THRM/actions/workflows/build-and-release.yml)
[![License](https://img.shields.io/github/license/TIANLI0/THRM)](LICENSE)
[![Stars](https://img.shields.io/github/stars/TIANLI0/THRM?style=flat)](https://github.com/TIANLI0/THRM/stargazers)

[官网](https://thrm.tianli0.top) ·
[下载](#下载与安装) ·
[更新日志](CHANGELOG.md) ·
[功能](#主要功能) ·
[设备兼容性](#设备兼容性) ·
[常见问题](#常见问题) ·
[开发与构建](#开发与构建) ·
[参与贡献](#参与贡献) ·
[♥ 赞助 / Sponsor](https://tianli-shop.fourthwall.com/)

</div>

> [!IMPORTANT]
> 普通用户只需要从 [官网](https://thrm.tianli0.top/#download)（国内可直接下载）或 [Releases](https://github.com/TIANLI0/THRM/releases/latest) 下载对应安装包，不需要安装 Go、Bun、Wails、Node.js 或 .NET SDK。

> [!WARNING]
> THRM 是由社区开发的第三方开源项目，与飞智官方无关。自定义转速、非官方最低转速和实验性功能可能带来额外风险，请根据设备实际情况谨慎使用。

## THRM 是什么

THRM 是一款面向飞智 BS 系列笔记本压风式散热器的第三方桌面控制工具。

它由独立运行的后台核心服务负责设备通信、温度监控与风扇控制，即使关闭主窗口，也可以继续在系统托盘中保持控温。

THRM 支持固定挡位、可编辑风扇曲线、自适应学习、功耗辅助控温、分时方案、噪音校准、RGB 灯效、温度历史与诊断导出。

## 设备兼容性

| 设备         | 通信方式 | 支持状态 | 连接说明              |
| ---------- | ---- | :--: | ----------------- |
| 飞智 BS1     | BLE  |   ✅  | 设备通电后由 THRM 扫描并连接 |
| 飞智 BS2     | HID  |   ✅  | 先在系统蓝牙设置中完成配对     |
| 飞智 BS2 Pro | HID  |   ✅  | 先在系统蓝牙设置中完成配对     |
| 飞智 BS3     | HID  |   ✅  | 先在系统蓝牙设置中完成配对     |
| 飞智 BS3 Pro | HID  |   ✅  | 先在系统蓝牙设置中完成配对     |

BS2、BS2 Pro、BS3 和 BS3 Pro 在完成系统蓝牙配对后，会以 HID 设备形式与 THRM 通信。

不同设备固件、供电能力和硬件版本可能具有不同的最高转速及灯效能力，THRM 会根据设备实际上报的能力进行控制。

## 主要功能

### 风扇控制

* 根据 CPU、GPU 或两者最高温度自动调节转速
* 可视化编辑温度—转速曲线
* 固定转速与手动挡位控制
* 自定义各挡位的具体 RPM
* 多套曲线方案创建、重命名与切换
* 使用方案码导入或分享曲线
* 按星期和时间段自动切换曲线方案

### SmartControl 智能控温

在「风扇曲线」打开「智能变频」，保留默认开启的「自适应学习」即可。日常使用无需跑压力测试、测噪音或定期重置。手动挡位下学习会暂停。

* 持续升温时加快响应，负载回落后逐渐减速，让机身余热有时间散去。明显高温会直接参与调速，仍遵守方案的转速范围和升降速限制。
* 外置风扇到速后至少等待 12 秒，再连续观察至少 24 秒。温度还在漂移、负载突变或转速反馈失效时，暂不写入学习结果。
* 能读到 CPU、GPU 功耗和内置风扇转速时，会用它们排除负载变化。缺少功耗时仍可根据温度和外置风扇实测转速学习。
* 默认使用「均衡」和 68°C。目标温度用于指导稳态微调，实际温度取决于负载和散热能力。接近目标时逐步撤回学到的降速，达到目标后至少按基础曲线计算转速需求。
* 「学习偏好与记录」可切换均衡、散热优先或静音优先，查看和重置当前方案的偏移。各方案分别保存学习结果，手动改过的曲线点从新设定值开始学习。

### 噪音校准

* 通过麦克风测量不同 RPM 下的相对噪音
* 自动生成转速—噪音档案
* 检测明显的噪音拐点与疑似共振区间
* 将测量结果用于静音学习优化

### 硬件监控

* CPU、GPU 实时温度
* CPU、GPU 实时功耗
* 散热器当前转速和目标转速
* Windows 下可将散热器实时转速输出到 RTSS 游戏内叠加层
* 温度、功耗与风扇转速历史趋势
* 图表时间范围缩放与详细统计
* 自定义 CPU/GPU 设备和传感器
* 支持多个 CPU 传感器取平均值
* 可停用 GPU 监测，避免混合显卡笔记本低负载时持续唤醒独立显卡
* 部分华硕、联想拯救者和机械革命机型可读取笔记本内置 CPU/GPU 风扇转速

> 笔记本内置风扇读取依赖具体厂商接口，不支持的机型会自动隐藏相关数据，不影响散热器控制。

### 设备与灯效

* 设备状态、工作模式和最大转速能力读取
* 智能启停
* 通电自启动
* 挡位灯控制
* RGB 亮度与动画速度调节
* 智能温控、单色、多色、旋转、流光和呼吸灯效
* 系统睡眠或休眠时自动停止风扇并关闭灯光
* HID 接口重新出现后自动恢复连接

### 桌面端体验

* 系统托盘后台运行
* 开机自启动
* 全局快捷键切换手动挡位、智能变频和曲线方案
* 记忆窗口位置、大小与最大化状态
* 浅色、深色、跟随系统及自定义主题
* Windows 亚克力、云母和云母 Alt 窗口材质
* 简体中文、English、日本語、한국어、Русский
* 应用内检查、下载并安装更新
* 调试日志和一键导出诊断包
* 部分联想拯救者机型支持 Fn+Q 性能模式联动

## 下载与安装

前往：

**[THRM 官网](https://thrm.tianli0.top/#download)**（国内推荐，安装包由官网服务器转发）或 **[GitHub Releases](https://github.com/TIANLI0/THRM/releases/latest)**

### Windows

支持 Windows 10 / Windows 11 x64。

| 文件                          | 用途            |
| --------------------------- | ------------- |
| `THRM-amd64-installer.exe`  | 推荐，大多数用户选择此版本 |
| `THRM-windows-portable.zip` | 便携版本，可解压后运行   |

推荐使用安装程序。安装完成后启动 THRM，后台核心服务和温度桥接组件会自动运行。

便携版用户解压全部文件后，应直接运行 `THRM.exe`，不要单独移动或删除以下组件：

```text
THRM.exe
THRM Core.exe
PawnIO_setup.exe
bridge/
```

便携版的 `bridge/THRM TempBridge.exe` 也包含在自动签名范围内。

Windows 温度监控使用 LibreHardwareMonitor 和 PawnIO。安装程序会处理所需组件；如果便携版无法读取 CPU 温度，可以手动运行目录中的 `PawnIO_setup.exe`。

### 代码签名

THRM 的 Windows 发布包（安装包、卸载程序、`THRM.exe`、`THRM Core.exe`、`THRM TempBridge.exe`）使用 Certum 签发的代码签名证书签名，并带有 RFC 3161 时间戳。签名由 GitHub Actions 从本仓库公开源码构建后自动完成，私钥保存在 Certum 云端 HSM 中。构建流程与签名范围详见 **[代码签名策略](CODE_SIGNING_POLICY.md)**。

请只从 [GitHub Releases](https://github.com/TIANLI0/THRM/releases) 下载；Pull Request、普通分支构建和 CI 临时构建不签名，带标签的正式发布和通过 workflow_dispatch 生成的预发布会自动签名。

包含 `-test` 的标签（例如 `v0.0.0-test.1`）会创建 GitHub 预发布，更新日志会明确标注为测试版本。

### Linux

Linux 版本目前主要面向 x86_64 桌面发行版，推荐使用 Debian、Ubuntu 或其衍生发行版。

Linux 版本不使用 Windows 专用的 PawnIO 和 TempBridge，而是通过系统传感器接口和 NVML 等原生方式读取温度与功耗。

CPU package 功耗在 Intel 平台通过 RAPL 读取。部分内核/发行版限制 `energy_uj` 的读取权限；这种情况下可以按需给独立的 `thrm-rapl-helper` 设置最小文件 capability：

```bash
sudo setcap cap_dac_read_search+ep "$(command -v thrm-rapl-helper)"
```

未设置 capability 或非 Intel RAPL 平台下，CPU 功耗不可用，不影响温度和风扇控制。

#### Debian 安装包

下载对应的 `.deb` 文件后执行：

```bash
sudo apt install ./thrm_<version>_amd64.deb
```

安装包会同时安装应用、后台核心服务、桌面入口和飞智 HID 设备的 udev 规则。

#### Arch Linux 安装包

Arch、CachyOS、Manjaro 等发行版下载 `.pkg.tar.zst` 后执行：

```bash
sudo pacman -U ./thrm-bin-<version>-1-x86_64.pkg.tar.zst
```

该包由仓库根目录的 `PKGBUILD` 通过 `makepkg` 生成，安装当前 CI 已构建好的二进制，
不会在打包阶段重新下载旧版本或要求系统安装 Go/Bun。包内使用标准路径：

```text
/usr/bin/thrm
/usr/bin/thrm-core
/usr/lib/udev/rules.d/99-flydigi-fan.rules
/usr/share/applications/thrm.desktop
```

#### 便携安装包

```bash
tar -xzf THRM-linux-amd64-portable.tar.gz
cd THRM-linux-amd64

chmod +x install.sh
./install.sh

thrm
```

默认安装到：

```text
~/.local/bin/thrm
~/.local/bin/thrm-core
```

系统需要 GTK 3、WebKit2GTK 4.1、hidapi 和 udev。使用 BS1 时还需要正常运行的 BlueZ 蓝牙服务。

#### Nix / NixOS（社区维护）

```bash
nix run github:TIANLI0/THRM
```

NixOS 可导入 `nixosModules.default` 并设置 `programs.thrm.enable = true;`，会一并安装 udev 规则和 RAPL 权限。该包固定构建正式版 tag，更新可能略晚于正式发布，详见 [nix/README.md](nix/README.md)。

> [!NOTE]
> Linux 支持仍在持续完善。Windows 专属的 PawnIO、云母窗口材质、静默更新以及部分厂商硬件联动在 Linux 上不可用。

### macOS（实验性）

macOS 版本是同时包含 Apple Silicon 与 Intel 的 universal 包，要求 macOS 13 Ventura 或更高版本，目前需要自行构建（见下文“macOS 构建”），CI 会为每次提交产出未公证的 `.dmg`。

* GUI 与核心服务打包在同一个 `THRM.app` 中，核心以菜单栏图标常驻，不占 Dock。
* 应用只做了 ad-hoc 签名、没有 Apple 公证，首次打开前需要移除隔离属性：

  ```bash
  xattr -dr com.apple.quarantine /Applications/THRM.app
  ```

* 首次连接 BS1 时系统会请求蓝牙权限；全局快捷键需要在“系统设置 → 隐私与安全性 → 辅助功能”中允许 THRM。
* CPU 温度来自系统传感器（Apple Silicon 读 PMU/簇温度，Intel 读 SMC），不需要额外驱动。
* 开机自启动通过 `~/Library/LaunchAgents/top.tianli0.thrm.core.plist` 实现，可在“系统设置 → 通用 → 登录项”中管理。

> [!NOTE]
> macOS 暂不支持：固件更新、休眠/唤醒联动、RTSS 游戏内显示、PawnIO 与厂商笔记本风扇联动、自动安装更新。

## 快速开始

1. 为散热器正常供电。
2. 根据型号完成连接：

   * BS1：保持设备蓝牙广播开启，THRM 会自动扫描。
   * BS2 / BS2 Pro / BS3 / BS3 Pro：先在系统蓝牙设置中完成配对。
3. 启动 THRM。
4. 在状态页确认设备型号、温度和风扇转速均已显示。
5. 打开“智能变频”，或在曲线页选择适合自己的控制方案。
6. 关闭主窗口后，THRM 默认继续在系统托盘后台运行。

## 配置与数据

Linux 配置遵循 XDG Base Directory 规范：

```text
$XDG_CONFIG_HOME/thrm/config.json
```

未设置 `XDG_CONFIG_HOME` 时为：

```text
~/.config/thrm/config.json
```

窗口状态和自定义主题也位于该配置目录；温度历史属于运行状态，保存在：

```text
$XDG_STATE_HOME/thrm/telemetry/history.bin
```

未设置 `XDG_STATE_HOME` 时为 `~/.local/state/thrm/telemetry/history.bin`。

Windows 配置仍位于：

```text
%USERPROFILE%\.thrm\config.json
```

Linux 不会在 `/usr/bin`、`/opt` 或 `/var/log` 中创建可变数据。旧版本的
`~/.thrm` 和 `.bs2pro-controller` 配置会在首次运行时自动迁移到 XDG 配置目录。
旧 `/opt/thrm/telemetry/history.bin` 若属于当前用户，也会复制到新的 XDG 状态目录，
原文件会保留。
Windows 便携版仍保留安装目录配置回退以兼容原有行为。

Windows 运行日志保存在安装目录的 `logs` 文件夹中；Linux 优先写入 systemd journal，不会尝试写入通常需要 root 权限的 `/var/log`。可使用以下命令查看 Linux 日志：

```bash
journalctl --identifier=thrm --identifier=thrm-core --since today
journalctl --follow --identifier=thrm --identifier=thrm-core
```

macOS 配置、窗口状态与温度历史位于 `~/Library/Application Support/THRM`，日志写入 `~/Library/Logs/THRM`（可在“控制台”应用中查看）。

在不提供 systemd journal 的 Linux 环境中，日志会输出到 stderr，并轮转写入 `$XDG_STATE_HOME/thrm/logs`（默认 `~/.local/state/thrm/logs`）。设置页的“导出诊断包”会一并收集这些文件或 journal 日志。

## 常见问题

### 设备无法连接

1. 确认散热器已经正常供电。
2. 确认设备型号与连接方式匹配。
3. BS2、BS2 Pro、BS3 和 BS3 Pro 需要先在系统蓝牙设置中完成配对。
4. 关闭可能占用设备的飞智官方软件或其他第三方控制工具。
5. 删除系统中原有的蓝牙配对记录，重新配对后再启动 THRM。
6. 断开设备供电，等待数秒后重新连接。

BS1 无法扫描时，可以尝试长按设备按键，重新进入蓝牙广播状态。

### CPU 或 GPU 温度显示为 0

Windows 用户可以依次尝试：

1. 在设置页重新初始化温度监控。
2. 关闭其他硬件监控或风扇控制软件。
3. 重新安装或更新 PawnIO。
4. 重启计算机。
5. 以管理员身份运行 THRM。

如果混合显卡笔记本只需要使用 CPU 温度控温，可以关闭 GPU 监测，避免独立显卡被后台轮询唤醒。

### 如何在游戏内显示散热器转速

此功能仅支持 Windows，并需要预先安装 [RivaTuner Statistics Server](https://www.guru3d.com/download/rtss-rivatuner-statistics-server-download/)。

1. 启动 RTSS，确认目标游戏的 Application detection level 未设置为 `None`。
2. 启动 THRM，在“系统设置”中开启“RTSS 屏幕显示”。
3. 根据需要选择 250 毫秒、500 毫秒、1 秒或 2 秒的刷新频率。
4. 连接散热器并启动游戏，叠加层中会显示 `Cooler Fan: <转速> RPM`。

刷新频率只限制 THRM 写入 RTSS 共享内存的频率，不会改变散热器数据采样、风扇曲线或智能控温的响应速度。默认 1 秒适合大多数场景。

THRM 直接使用 RTSS 官方共享内存接口，不需要安装 MSI Afterburner。建议让 THRM 与 RTSS 使用相同的权限级别；如果其中一个以管理员身份运行，另一个也应以管理员身份运行。RTSS 晚于 THRM 启动或中途重启时，THRM 会自动重新连接。

#### 调整转速显示位置（可选）

转速默认显示在现有 RTSS 项目下方，一般无需额外设置。需要调整时，可以在 THRM 的“转速显示位置”中选择：

* **在 THRM 中调整**：使用方向按钮或键盘移动转速，不修改 RTSS 布局。
* **在 RTSS 中调整**：使用 RTSS OverlayEditor 管理位置。若要单独拖动转速，请先关闭 OverlayEditor，再由 THRM 配置定位图层；修改前会自动备份当前布局。配置完成后，重新打开 OverlayEditor，拖动定位图层并保存即可。

两种方式可以随时切换，已有的位置设置会保留。

### 核心服务不可用

确认以下文件仍位于安装目录：

```text
THRM Core.exe
```

安全软件可能会隔离未签名或较新的开源程序。请确认安装包来自本仓库 Releases 页面，再检查安全软件的隔离区。

恢复文件后重新启动 THRM；问题仍然存在时，建议重新安装。

### Linux 无权访问设备

确认 udev 规则已安装：

```bash
sudo cp scripts/99-flydigi-fan.rules /etc/udev/rules.d/
sudo udevadm control --reload-rules
sudo udevadm trigger
```

完成后重新连接设备，必要时注销并重新登录桌面会话。

### 关闭窗口后程序仍然运行

THRM 默认最小化到系统托盘，以便继续自动控温。

如需完全退出，请在托盘图标菜单中选择“退出”。

### 如何反馈问题

提交 Issue 前，请准备：

* THRM 版本
* 操作系统及版本
* 散热器型号
* 问题复现步骤
* 设置页导出的诊断包
* 必要的截图或录屏

反馈入口：

**[GitHub Issues](https://github.com/TIANLI0/THRM/issues)**

诊断包可能包含设备和系统硬件信息。上传前请自行检查其中内容，不要公开包含隐私的信息。

<details>
<summary><strong>English overview</strong></summary>

THRM is an open-source, third-party desktop controller for Flydigi BS-series laptop coolers.

### Supported devices

* Flydigi BS1 — BLE
* Flydigi BS2 — HID
* Flydigi BS2 Pro — HID
* Flydigi BS3 — HID
* Flydigi BS3 Pro — HID

BS2, BS2 Pro, BS3 and BS3 Pro must first be paired through the operating system's Bluetooth settings.

### Highlights

* Automatic temperature-based fan control
* Editable fan curves and multiple profiles
* Fixed RPM and manual gear control
* Automatic per-profile learning from sustained temperatures and measured cooler speed
* Power-aware response to rising temperatures and gradual slowdown as the laptop cools
* Temperature, power and fan history
* Optional GPU monitoring disable switch
* Noise calibration and resonance avoidance
* Scheduled profile switching
* RGB lighting controls
* Tray mode, autostart and global hotkeys
* Automatic device reconnection
* Optional RTSS OSD output for cooler fan RPM on Windows
* In-app updates and diagnostics export
* Windows, Linux and (experimental) macOS builds
* Simplified Chinese, English, Japanese, Korean and Russian interfaces

Download the latest installer or portable package from the [Releases page](https://github.com/TIANLI0/THRM/releases/latest).

THRM is an independent community project and is not affiliated with or endorsed by Flydigi.

</details>

<details>
<summary><strong>开发与构建</strong></summary>

## 技术架构

```text
┌───────────────────────────────────────────────┐
│                  THRM GUI                     │
│        Wails + Next.js + React WebView        │
└──────────────────────┬────────────────────────┘
                       │ IPC
                       ▼
┌───────────────────────────────────────────────┐
│                 THRM Core                     │
│                                               │
│  ├─ HID / BLE 设备通信                        │
│  ├─ SmartControl 智能控温                     │
│  ├─ 曲线、计划、快捷键和托盘                  │
│  ├─ 配置、日志与诊断                          │
│  └─ 温度与硬件监控                            │
└───────────────┬───────────────────┬───────────┘
                │                   │
                ▼                   ▼
       Windows TempBridge     Linux 原生传感器
       LibreHardwareMonitor   hwmon / gopsutil
       PawnIO                 nvidia-smi
```

GUI 与 Core 采用独立进程设计。关闭 GUI 后，Core 可以继续维持设备连接、温度采样和自动控温。

Windows 通过命名管道通信，Linux 与 macOS 使用 Unix Domain Socket。

## 技术栈

| 模块           | 技术                                      |
| ------------ | --------------------------------------- |
| 后端           | Go 1.27.5                               |
| 桌面框架         | Wails v3                                |
| 前端           | Next.js 16、React 19、TypeScript          |
| UI           | Tailwind CSS 4、Radix UI、shadcn/ui       |
| 动画与图表        | Framer Motion、Recharts                  |
| 状态管理         | Zustand                                 |
| Windows 温度桥接 | C#、.NET 8、LibreHardwareMonitor、PawnIO   |
| HID          | `github.com/sstallion/go-hid`           |
| BLE          | `tinygo.org/x/bluetooth`                |
| 系统托盘         | `fyne.io/systray`                       |
| IPC          | Windows Named Pipe / Unix Domain Socket |
| 日志           | Zap、Lumberjack、systemd journal             |

## 目录结构

```text
THRM/
├── main.go                         # GUI 入口
├── app.go                          # Wails 绑定入口
├── cmd/
│   └── core/                       # 后台核心服务
├── internal/
│   ├── bridge/                     # Windows TempBridge 管理
│   ├── config/                     # 配置读写与迁移
│   ├── coreapp/                    # Core 生命周期和业务编排
│   ├── curveprofiles/              # 曲线方案管理
│   ├── device/                     # HID / BLE 设备通信
│   ├── deviceproto/                # 飞智设备协议
│   ├── guiapp/                     # GUI 对外 API
│   ├── ipc/                        # 跨进程通信
│   ├── rtss/                       # RTSS 共享内存 OSD 输出
│   ├── smartcontrol/               # 智能控温算法
│   ├── temperature/                # 温度和功耗读取
│   ├── theme/                      # 主题系统
│   └── tray/                       # 系统托盘
├── bridge/
│   └── TempBridge/                 # C# 温度桥接程序
├── frontend/                       # Next.js 前端
├── scripts/                        # 安装、验证和设备脚本
├── nix/                            # Nix Flake 打包（社区维护）
├── build/
│   └── windows/installer/          # 安装程序（FluentSetup 的 fluentsetup.json）
└── .github/workflows/              # CI、构建与发布
```

## 开发环境

### 通用依赖

* Go 1.27.5+
* Bun
* Git
* Wails v3 CLI（wails3）

在仓库根目录运行以下命令，安装与 `go.mod` 一致的 Wails CLI。升级 Wails 时，`frontend/package.json` 中的 `@wailsio/runtime` 也要固定到同一版本。

```bash
go install "github.com/wailsapp/wails/v3/cmd/wails3@$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)"
```

### Windows 额外依赖

* .NET SDK 8.0+
* go-winres
* [FluentSetup](https://github.com/TIANLI0/FluentSetup/releases) 的 `fluentsetup` 命令行（在 PATH 中，或用环境变量 `FLUENTSETUP` 指向它），用于生成安装程序

```bash
go install github.com/tc-hib/go-winres@v0.3.3
```

### Linux 额外依赖

Ubuntu / Debian：

```bash
sudo apt update
sudo apt install \
  build-essential \
  pkg-config \
  libgtk-4-dev \
  libwebkitgtk-6.0-dev \
  libhidapi-dev \
  libudev-dev
```

使用 BS1 时还需要 BlueZ。

## 本地开发

```bash
go mod download

cd frontend
bun install
cd ..

wails3 task dev
```

前端调用的 Go 方法、数据模型与事件载荷类型都由 `wails3 task bindings` 从 Go 源码生成到
`frontend/bindings`；修改了 `internal/guiapp` 的导出方法或 `events.go` 里注册的事件后需重新生成。
版本号的唯一来源是 `build/config.yml` 的 `info.version`。

## Windows 构建

首先构建 TempBridge：

```bat
build_bridge.bat
```

随后构建 THRM：

```bat
build.bat
```

主要输出：

```text
build/bin/THRM.exe
build/bin/THRM Core.exe
build/bin/bridge/THRM TempBridge.exe
build/bin/THRM-amd64-installer.exe
```

`build_bridge.bat` 会同步 LibreHardwareMonitor 源码、构建 TempBridge，并准备 PawnIO 安装程序。

## Linux 构建

```bash
chmod +x build.sh
./build.sh
```

输出：

```text
build/thrm
build/thrm-core
```

已有这两个构建产物后，可直接在 Arch 系发行版上生成 pacman 包，不会再次编译：

```bash
makepkg -f
sudo pacman -U ./thrm-bin-*.pkg.tar.zst
```

## macOS 构建

需要 Xcode Command Line Tools（`xcode-select --install`）、Go、Bun 与 Wails v3 CLI，必须在 Mac 上构建（依赖 cgo 与 Cocoa/IOKit/CoreBluetooth）：

```bash
./build.sh
```

输出：

```text
build/bin/THRM.app
build/bin/THRM-macos-universal.dmg
```

`THRM.app/Contents/MacOS` 下同时包含 GUI（`THRM`）与核心服务（`thrm-core`），两者都是 arm64 + x86_64 的 universal 二进制。只需要单一架构时可设置 `THRM_MACOS_ARCHS=arm64`。

## 测试与检查

```bash
go test ./...

cd frontend
bun run build
```

Pull Request 和推送到主要分支时，GitHub Actions 会分别构建 Windows 与 Linux 版本。

## 更新日志与发布

将用户可见的变化写入仓库根目录 [CHANGELOG.md](CHANGELOG.md) 的 `## [Unreleased]` 下，用 `###` 分组。发布时，GitHub Actions 只取目标章节的正文。应用和官网都从 GitHub Release 读取这份内容。

| 发布方式 | 选取规则 |
| --- | --- |
| 推送正式标签，如 `v3.10.0` 或 `V3.10.0` | 只取 `## [3.10.0]`。版本后缀也要完整匹配。 |
| 手动运行 Build and Release 并勾选 `publish_release` | 优先取同名标签的章节，如 `## [nightly-20261216]`，没有时取 `## [Unreleased]`，并加上预览提示。 |
| 推送测试标签，如 `v0.0.0-test.1` | 优先取 `## [0.0.0-test.1]`，没有时取 `## [Unreleased]`，并加上测试提示。 |

正式发布前，把 `## [Unreleased]` 改为 `## [版本号] - YYYY-MM-DD`，再在上方留一个空的 `## [Unreleased]`。同步更新 [build/config.yml](build/config.yml) 的 `info.version` 后再打标签。仅修改日志不会触发发布。版本重复、所需章节缺失或正文为空时，工作流会在打包和签名前报错。

在仓库根目录用 Python 3.9 或更高版本预览发布正文并运行测试。

```bash
python scripts/release_notes.py stable v3.10.0
python scripts/release_notes.py preview nightly-20261216
python scripts/release_notes.py test v0.0.0-test.1
python -m unittest scripts.test_release_notes
```

GitHub Release 包含以下安装包和便携版。

```text
THRM-amd64-installer.exe
THRM-windows-portable.zip
THRM-linux-amd64-portable.tar.gz
thrm_<version>_amd64.deb
thrm-bin-<version>-1-x86_64.pkg.tar.zst
```

</details>

## 参与贡献

欢迎提交 Issue 和 Pull Request。

1. Fork 本仓库。
2. 从 `dev` 或目标基础分支创建功能分支。
3. 保持修改范围清晰，并补充必要测试。
4. 确认 Go 测试和前端构建通过。
5. 在 Pull Request 中说明改动目的、实现方式和验证结果。

建议分支名称：

```text
feat/feature-name
fix/problem-name
docs/readme-update
```

建议提交信息：

```text
feat: add ...
fix: resolve ...
docs: update ...
refactor: simplify ...
```

涉及新设备协议时，请避免在公开 Issue 中上传包含个人标识信息的完整蓝牙抓包；可以先联系维护者确认安全的提交方式。

## 作者与联系

* **TIANLI0**
* GitHub：[@TIANLI0](https://github.com/TIANLI0)
* Email：[wutianli@tianli0.top](mailto:wutianli@tianli0.top)
* 问题反馈：[GitHub Issues](https://github.com/TIANLI0/THRM/issues)

## 致谢

感谢以下项目及所有参与测试、反馈和贡献的社区成员：

* [Wails](https://wails.io/)
* [Next.js](https://nextjs.org/)
* [LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor)
* [PawnIO](https://pawnio.eu/)
* [项目贡献者](https://github.com/TIANLI0/THRM/graphs/contributors)
* 飞智 BS 系列设备用户与测试者

## 免责声明

THRM 是独立开发的第三方开源软件，与飞智官方不存在从属、授权或合作关系。

使用本项目提供的自定义转速、灯效、设备调试和实验性功能所造成的设备异常、数据损失或其他问题，由使用者自行承担。

请勿在不了解设备能力的情况下长期使用低于官方设计范围的转速，或尝试超出设备实际能力的参数。

## 开源许可

本项目使用 [MIT License](LICENSE) 开源。

## 策略文档

* [代码签名策略](CODE_SIGNING_POLICY.md) —— 构建与签名流程、签名范围、分发渠道
* [隐私政策](PRIVACY.md) —— THRM 不收集任何数据；本地存储与网络行为说明
