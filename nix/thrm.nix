# THRM 的 Nix 打包。
#
# 构建的是 GitHub 上的正式版 tag（v${version}），不读取当前工作树，
# 所以 main 上的日常提交不会影响已发布的 flake。升级版本见 nix/update.sh。
{
  lib,
  stdenvNoCC,
  buildGoModule,
  fetchFromGitHub,
  pkg-config,
  makeWrapper,
  bun,
  nodejs,
  gtk4,
  webkitgtk_6_0,
  libsoup_3,
  hidapi,
  udev,
  libx11,
  gdk-pixbuf,
  glib,
}:

let
  # 以下四行由 nix/update.sh 自动改写，保持 `  name = "value";` 的格式。
  version = "3.9.0";
  srcHash = "sha256-6zX7tNJutSd0KNn1VLBtXla6StfpXsfQMRgXE7f3ON4=";
  vendorHash = "sha256-/eyFSBWn8iYBhDq8nUV/IwOHtBYzDfhhgzvWqcNz2gM=";
  frontendDepsHash = "sha256-Aabx1FflTvcsZjSvOolVfjOke3b3TQKikNwgLc4XcFs=";

  src = fetchFromGitHub {
    owner = "TIANLI0";
    repo = "THRM";
    tag = "v${version}";
    hash = srcHash;
  };

  # 沙箱构建不能联网，先用固定输出哈希的派生把 frontend/node_modules 固化下来。
  frontendDeps = stdenvNoCC.mkDerivation {
    pname = "thrm-frontend-deps";
    inherit version src;

    nativeBuildInputs = [
      bun
      nodejs
    ];

    dontConfigure = true;
    dontFixup = true;

    buildPhase = ''
      runHook preBuild
      export HOME=$TMPDIR
      cd frontend
      bun install --frozen-lockfile --no-progress
      runHook postBuild
    '';

    installPhase = ''
      runHook preInstall
      mkdir -p $out
      cp -a node_modules $out/node_modules
      runHook postInstall
    '';

    outputHashMode = "recursive";
    outputHashAlgo = "sha256";
    outputHash = frontendDepsHash;
  };

  # Next.js 静态导出；main.go 通过 //go:embed all:frontend/dist 嵌入。
  frontend = stdenvNoCC.mkDerivation {
    pname = "thrm-frontend";
    inherit version src;

    nativeBuildInputs = [
      bun
      nodejs
    ];

    dontConfigure = true;
    dontFixup = true;

    buildPhase = ''
      runHook preBuild
      export HOME=$TMPDIR
      export NEXT_TELEMETRY_DISABLED=1
      cd frontend
      cp -a ${frontendDeps}/node_modules node_modules
      chmod -R u+w node_modules
      patchShebangs node_modules
      bun run build
      runHook postBuild
    '';

    installPhase = ''
      runHook preInstall
      cp -a dist $out
      runHook postInstall
    '';
  };
in
buildGoModule {
  pname = "thrm";
  inherit version src vendorHash;

  # 与官方 Linux 构建一致：Wails v3 默认链接 GTK 4 + WebKitGTK 6.0；
  # go-hid 需要 hidapi/libudev，全局快捷键需要 X11。
  nativeBuildInputs = [
    pkg-config
    makeWrapper
  ];
  buildInputs = [
    gtk4
    webkitgtk_6_0
    libsoup_3
    hidapi
    udev
    libx11
    gdk-pixbuf
    glib
  ];

  env.CGO_ENABLED = "1";

  subPackages = [
    "."
    "cmd/core"
    "cmd/rapl-helper"
  ];
  tags = [ "production" ];
  ldflags = [
    "-s"
    "-w"
    "-X github.com/TIANLI0/THRM/internal/version.BuildVersion=${version}"
  ];

  # 测试依赖真实桌面会话和设备，沙箱里跑不了。
  doCheck = false;

  # 只有主程序需要前端产物，Go 依赖的 vendor 派生不用等它。
  overrideModAttrs = _: { preBuild = ""; };

  preBuild = ''
    cp -a ${frontend} frontend/dist
  '';

  postInstall = ''
    # thrm 按自身所在目录查找 thrm-core，三个程序必须放在同一目录。
    mv $out/bin/THRM $out/bin/thrm
    mv $out/bin/core $out/bin/thrm-core
    mv $out/bin/rapl-helper $out/bin/thrm-rapl-helper

    # NixOS 的 NVIDIA 用户态库（NVML）在 /run/opengl-driver/lib，不在默认搜索路径里，
    # 不加的话独显温度和功耗会显示为 0。
    # /nix/store 只读，store 里的 rapl-helper 带不了 capability；
    # 有 NixOS 模块创建的 /run/wrappers/bin/thrm-rapl-helper 时优先用它，
    # 用户显式设置的 THRM_RAPL_HELPER 仍然优先。
    for prog in thrm thrm-core; do
      wrapProgram $out/bin/$prog \
        --suffix LD_LIBRARY_PATH : /run/opengl-driver/lib \
        --run 'if [ -z "''${THRM_RAPL_HELPER:-}" ] && [ -x /run/wrappers/bin/thrm-rapl-helper ]; then export THRM_RAPL_HELPER=/run/wrappers/bin/thrm-rapl-helper; fi'
    done

    install -Dm644 scripts/99-flydigi-fan.rules $out/lib/udev/rules.d/99-flydigi-fan.rules
    install -Dm644 packaging/linux/thrm.desktop $out/share/applications/thrm.desktop
    substituteInPlace $out/share/applications/thrm.desktop \
      --replace-fail /usr/bin/thrm $out/bin/thrm
    install -Dm644 build/appicon.png $out/share/icons/hicolor/1024x1024/apps/thrm.png
    install -Dm644 build/appicon.png $out/share/pixmaps/thrm.png
  '';

  meta = {
    description = "Third-party controller for Flydigi BS-series laptop coolers";
    homepage = "https://github.com/TIANLI0/THRM";
    changelog = "https://github.com/TIANLI0/THRM/releases/tag/v${version}";
    license = lib.licenses.mit;
    sourceProvenance = [ lib.sourceTypes.fromSource ];
    platforms = lib.platforms.linux;
    mainProgram = "thrm";
  };
}
