# THRM 的 Nix / NixOS 打包

社区维护的 Nix Flake，构建 THRM 的**正式版 tag**（当前 v3.9.0），使用与官方 Linux 包相同的 GTK 4 + WebKitGTK 6.0。flake 不读取仓库工作树，main 上的日常提交不会进入这个包；版本只在执行 `nix/update.sh` 并提交后才会更新，所以可能比最新正式版稍晚。

目前只在 `x86_64-linux` 上验证过；`aarch64-linux` 已声明但未在真机上测试。

## 快速使用

```bash
nix run github:TIANLI0/THRM      # 直接启动 GUI（需要图形会话）
nix build github:TIANLI0/THRM    # 构建，产物在 ./result
```

只装包时没有 udev 规则和 RAPL 权限，普通用户可能无法访问设备，建议在 NixOS 上使用下面的模块。

## NixOS 模块

在系统 flake 里加入 input 并导入模块：

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    thrm.url = "github:TIANLI0/THRM";
  };

  outputs = { nixpkgs, thrm, ... }: {
    nixosConfigurations.host = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        thrm.nixosModules.default
        ./configuration.nix
      ];
    };
  };
}
```

`configuration.nix`：

```nix
{
  programs.thrm.enable = true;

  # 普通用户读写飞智 HID / 蓝牙设备所需
  users.users.<用户名>.extraGroups = [ "input" "bluetooth" ];
}
```

`programs.thrm.enable` 会：

- 安装 THRM 和 udev 规则；
- 创建带 `cap_dac_read_search+ep` 的 `/run/wrappers/bin/thrm-rapl-helper`，用于读取 Intel CPU 功耗（`/nix/store` 只读，store 里的二进制没法 `setcap`），并设置 `THRM_RAPL_HELPER` 指向它。

需要换成别的包时用 `programs.thrm.package` 覆盖。执行 `sudo nixos-rebuild switch` 后重新插拔设备，或者执行：

```bash
sudo udevadm control --reload-rules
sudo udevadm trigger --subsystem-match=usb --subsystem-match=hidraw
```

## 打包产物

```text
$out/bin/thrm               GUI（内嵌前端）
$out/bin/thrm-core          后台核心服务，由 GUI 自动拉起
$out/bin/thrm-rapl-helper   读取 Intel RAPL 功耗
$out/lib/udev/rules.d/99-flydigi-fan.rules
$out/share/applications/thrm.desktop
```

`thrm` 和 `thrm-core` 经过 wrapper 包装，会追加 `/run/opengl-driver/lib` 到 `LD_LIBRARY_PATH`，否则 NixOS 上找不到 NVIDIA 的 NVML，独显温度和功耗会显示为 0。不要绕过 wrapper 直接运行裸二进制。

## 升级版本

版本号和三个哈希都在 `nix/thrm.nix` 开头，用脚本更新：

```bash
nix/update.sh            # 升级到最新正式版 tag
nix/update.sh 3.10.0     # 升级到指定版本
nix/update.sh --check    # 只检查，有新版本时退出码为 10
```

脚本只修改 `nix/thrm.nix`，构建和 `nix flake check` 都通过后才保留修改，不会提交或发布任何东西。确认无误后手动提交即可。

如果新版本的 `go.mod` 要求的 Go 比 nixpkgs 里的新，构建会失败，先执行 `nix flake update` 更新 nixpkgs 再重试。

## 开发

```bash
nix develop      # Go、Bun、Node.js、wails3 以及 GTK / WebKit 开发库
nix fmt          # nixfmt
nix flake check  # 构建并检查所有输出
```

## 已知限制

- 打包时不跑上游单元测试（需要真实桌面会话和设备）。
- 内嵌的 WebKitGTK 需要非特权 user namespace 来启动沙箱；系统或容器禁用时会报 `bwrap: setting up uid map: Permission denied`，可设置 `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` 绕过（安全性由外层容器负责）。
- 没有 `/sys/class/powercap/intel-rapl:0` 的机器（部分 AMD、虚拟机）不显示 CPU 功耗。
