import type { TFunction } from 'i18next';
import { i18n } from './i18n';

// Keep presentation metadata separate from arbitrary text returned by Core.
export type StoreMessage = string | { key: string } | { coreError: string };

type TranslateFn = (key: string, options?: Record<string, string>) => string;

function resolveTranslator(t?: TFunction): TranslateFn {
  if (t) {
    return (key, options) => (options ? String(t(key, options)) : String(t(key)));
  }
  return (key, options) => (options ? String(i18n.t(key, options)) : String(i18n.t(key)));
}

export function isCoreServiceFailureDetail(detail?: string | null): boolean {
  const normalized = detail?.toLowerCase() ?? '';
  return (
    normalized.includes('core') ||
    normalized.includes('核心服务') ||
    normalized.includes('ipc') ||
    normalized.includes('服务器') ||
    normalized.includes('服务')
  );
}

const EXACT_MESSAGE_KEYS: Record<string, string> = {
  // Device errors
  '连接失败': 'store.errors.connectDevice',
  'Temperature source recovered; normal fan control resumed': 'store.errors.tempSourceRecovered',

  // Bridge & temperature status
  '桥接程序正在启动中': 'backendMessages.bridge.starting',
  '桥接程序已暂停（正在维护温度驱动）': 'backendMessages.bridge.held',
  '桥接程序已请求停止': 'backendMessages.bridge.stopping',
  '桥接程序返回空数据': 'backendMessages.bridge.emptyResponse',
  '桥接程序未连接': 'backendMessages.bridge.notConnected',
  '桥接程序输出流已关闭': 'backendMessages.bridge.outputClosed',
  '桥接程序在输出启动握手前已退出': 'backendMessages.bridge.exitedBeforeHandshake',
  '启动桥接程序失败': 'backendMessages.bridge.startFailed',
  'LibreHardwareMonitor 暂未返回有效温度传感器': 'backendMessages.bridge.noSensorsFound',
  'LibreHardwareMonitor 未发现有效温度传感器': 'backendMessages.bridge.noSensorsFound',
  '连续读取失败，正在重新初始化温度监控并重新获取硬件句柄...': 'backendMessages.bridge.reinitializing',

  // Core service & IPC
  '启动或探测核心服务失败': 'backendMessages.core.startOrProbeFailed',
  '核心服务 Ping 返回异常': 'backendMessages.core.pingFailed',
  '核心服务未运行且启动失败': 'backendMessages.core.notRunningAndStartFailed',
  'GUI 正在退出，已停止向核心服务发送请求': 'backendMessages.core.guiShuttingDown',
  '未连接到服务器': 'backendMessages.ipc.notConnected',

  // Device & fan control
  '设备尚未就绪或正在挂起': 'backendMessages.device.notReadyOrSuspended',
  '连接尝试已被取消': 'backendMessages.device.connectCancelled',
  '就绪超时，未收到有效状态帧': 'backendMessages.device.readyTimeout',
  '请先开启调试模式': 'backendMessages.device.debugModeRequired',
  '固件拒绝了自定义转速设置': 'backendMessages.device.customRpmRejected',
  '自定义转速需在 0..5000 RPM 之间': 'backendMessages.device.customRpmRange',
  '恢复手动挡位失败': 'backendMessages.device.restoreManualGearFailed',
  'Lenovo Legion Fn+Q 仅支持拯救者设备': 'backendMessages.device.legionOnly',

  // Curve profiles
  '未找到温控曲线方案': 'backendMessages.curve.notFound',
  '至少保留一个温控曲线方案': 'backendMessages.curve.keepAtLeastOne',
  '导入数据中没有可用的曲线方案': 'backendMessages.curve.importEmpty',
  '暂无可用温控曲线方案': 'backendMessages.curve.noneAvailable',
  '自定义转速模式下无法开启智能变频': 'backendMessages.curve.autoBlockedByCustomRpm',

  // Autostart
  '设置自启动需要管理员权限': 'backendMessages.autostart.adminRequired',
  '使用任务计划程序需要管理员权限，请以管理员身份运行程序进行设置': 'backendMessages.autostart.adminRequired',

  // Flydigi compat
  'THRM 正以 SYSTEM 身份运行，启用该兼容处理会把 THRM 自己也挡在门外': 'backendMessages.flydigi.runningAsSystem',
  '写入设备安全描述符需要管理员权限': 'backendMessages.flydigi.adminRequired',

  // PawnIO
  'PawnIO 安装器返回 183（已存在），已确认系统中仍有 PawnIO 安装记录。': 'backendMessages.pawnio.alreadyExistsWarning',
  'PawnIO 卸载超时': 'backendMessages.pawnio.uninstallTimeout',
  'PawnIO 安装超时': 'backendMessages.pawnio.installTimeout',

  // Firmware update
  '固件更新仅在调试模式下可用，请先开启调试模式': 'backendMessages.firmware.debugOnly',
  '无法识别设备型号，请先连接设备': 'backendMessages.firmware.unknownDevice',
  '暂无可用固件': 'backendMessages.firmware.noFirmware',
  '固件刷写目前仅支持 Windows': 'backendMessages.firmware.windowsOnly',
  '已有刷写任务在进行中': 'backendMessages.firmware.alreadyRunning',
  '刷写完成，设备已复位': 'backendMessages.firmware.flashCompleted',
  '未检测到下载模式设备：请按住按键后插入 USB，再重试': 'backendMessages.firmware.bootDeviceNotFound',

  // App updater
  '当前平台暂不支持自动安装更新，请手动下载安装包': 'backendMessages.update.unsupportedPlatform',
  '安装包没有有效的数字签名': 'backendMessages.update.unsignedInstaller',
  '重定向次数过多': 'backendMessages.update.tooManyRedirects',

  // Cooling benefit
  '散热收益测试至少需要两个转速档位': 'backendMessages.coolingBenefit.needTwoLevels',
  '尚无可导出的散热收益数据': 'backendMessages.coolingBenefit.nothingToExport',
};

function formatHardwareDetail(detail: string, translate: TranslateFn): string {
  // BuildHardwareMonitorError joins the exception and PawnIO status in this order.
  const match = detail.match(/^(?:([\s\S]+?)；)?PawnIO (驱动未安装，无法读取 CPU 温度：[\s\S]*|服务启动超时，可能正被系统或其它硬件监控工具占用；已继续使用兼容温度读取|服务检查失败: ([\s\S]+))$/);
  if (!match) {
    return Object.hasOwn(EXACT_MESSAGE_KEYS, detail) ? translate(EXACT_MESSAGE_KEYS[detail]) : detail;
  }

  const status = match[3]
    ? translate('backendMessages.pawnio.serviceCheckFailed', { detail: match[3] })
    : translate(match[2].startsWith('驱动未安装') ? 'backendMessages.pawnio.driverMissing' : 'backendMessages.pawnio.serviceTimeout');
  return match[1] ? match[1] + ' · ' + status : status;
}

// guiapp includes the platform's Core executable in this recovery instruction.
const coreUnavailable = /^核心服务不可用(?:[：:]\s*([\s\S]+?))?。请检查\s+(.+?)\s+是否仍在安装目录中，或是否被安全软件隔离。$/;

function formatBackendMessageInternal(raw: string, translate: TranslateFn, depth: number): string {
  const trimmed = raw.trim();
  if (!trimmed || depth > 3) {
    return raw;
  }

  if (Object.hasOwn(EXACT_MESSAGE_KEYS, trimmed)) {
    return translate(EXACT_MESSAGE_KEYS[trimmed]);
  }

  const coreMatch = trimmed.match(coreUnavailable);
  if (coreMatch) {
    const guidance = translate('store.coreService.unavailable', { executable: coreMatch[2] });
    return coreMatch[1]
      ? guidance + ' ' + formatBackendMessageInternal(coreMatch[1], translate, depth + 1)
      : guidance;
  }

  // Device safe-fallback error
  const fallbackMatch = trimmed.match(
    /^Temperature readings are unavailable; fan switched to safe fallback at (\d+) RPM$/,
  );
  if (fallbackMatch) {
    return translate('store.errors.safeFallbackActive', { rpm: fallbackMatch[1] });
  }

  // Bridge & TempBridge messages
  const consecutiveMatch = trimmed.match(
    /^未读取到有效的 CPU\/GPU 温度（连续失败 (\d+)\/(\d+)，达到阈值后将自动重新初始化温度监控）$/,
  );
  if (consecutiveMatch) {
    return translate('backendMessages.bridge.consecutiveFailures', {
      count: consecutiveMatch[1],
      limit: consecutiveMatch[2],
    });
  }

  if (trimmed.startsWith('桥接程序未返回有效温度（CPU/GPU 均为 0）')) {
    return translate('backendMessages.bridge.noValidTemp');
  }

  if (trimmed.startsWith('CPU/GPU 温度读取失败')) {
    return translate('backendMessages.bridge.readFailed');
  }

  const cpuWithDetailMatch = trimmed.match(/^未读取到 CPU 温度（硬件监控信息:\s*([\s\S]+)）[；;]/);
  if (cpuWithDetailMatch) {
    return translate('backendMessages.bridge.cpuTempReadFailedWithDetail', {
      detail: formatHardwareDetail(cpuWithDetailMatch[1], translate),
    });
  }

  if (trimmed.startsWith('未读取到 CPU 温度')) {
    return translate('backendMessages.bridge.cpuTempReadFailed');
  }

  const tempWithDetailMatch = trimmed.match(/^未读取到有效的 CPU\/GPU 温度[；;]硬件监控信息:\s*([\s\S]+)[；;]CPU 温度依赖 PawnIO/);
  if (tempWithDetailMatch) {
    return translate('backendMessages.bridge.tempReadFailedWithDetail', {
      detail: formatHardwareDetail(tempWithDetailMatch[1], translate),
    });
  }

  if (trimmed.startsWith('未读取到有效的 CPU/GPU 温度')) {
    return translate('backendMessages.bridge.tempReadFailed');
  }

  const startTimeoutMatch = trimmed.match(/^等待桥接程序启动(?:握手)?超时\s*\(timeout=([^)]+)\)$/);
  if (startTimeoutMatch) {
    return translate('backendMessages.bridge.startTimeout', { timeout: startTimeoutMatch[1] });
  }

  const startFailedMatch = trimmed.match(/^(?:启动桥接程序失败|桥接程序启动失败)[：:]\s*(.+)$/);
  if (startFailedMatch) {
    return translate('backendMessages.bridge.startFailedWithDetail', {
      detail: formatBackendMessageInternal(startFailedMatch[1], translate, depth + 1),
    });
  }

  const commFailedMatch = trimmed.match(/^桥接程序通信失败[：:]\s*(.+)$/);
  if (commFailedMatch) {
    return translate('backendMessages.bridge.commFailedWithDetail', {
      detail: formatBackendMessageInternal(commFailedMatch[1], translate, depth + 1),
    });
  }

  const cmdTimeoutMatch = trimmed.match(/^(?:发送|读取)\s+(.+?)\s+(?:命令|响应)超时\s*\(timeout=([^)]+)\)$/);
  if (cmdTimeoutMatch) {
    return translate('backendMessages.bridge.commandTimeout', {
      command: cmdTimeoutMatch[1],
      timeout: cmdTimeoutMatch[2],
    });
  }

  if (/^读取\s+.+?\s+响应失败[：:]\s*桥接程序输出流已关闭$/.test(trimmed)) {
    return translate('backendMessages.bridge.outputClosed');
  }

  // Core & IPC wrapped messages
  const coreNotConnectedMatch = trimmed.match(/^未连接到核心服务[：:]\s*(.+)$/);
  if (coreNotConnectedMatch) {
    return translate('backendMessages.core.notConnected', {
      detail: formatBackendMessageInternal(coreNotConnectedMatch[1], translate, depth + 1),
    });
  }

  const coreDisconnectedRestartMatch = trimmed.match(/^核心服务连接断开且重新启动失败[：:]\s*(.+)$/);
  if (coreDisconnectedRestartMatch) {
    return translate('backendMessages.core.disconnectedRestartFailed', {
      detail: formatBackendMessageInternal(coreDisconnectedRestartMatch[1], translate, depth + 1),
    });
  }

  const coreReconnectMatch = trimmed.match(/^重新连接核心服务失败[：:]\s*(.+)$/);
  if (coreReconnectMatch) {
    return translate('backendMessages.core.reconnectFailed', {
      detail: formatBackendMessageInternal(coreReconnectMatch[1], translate, depth + 1),
    });
  }

  const coreInternalMatch = trimmed.match(/^核心服务内部错误[：:]\s*(.+)$/);
  if (coreInternalMatch) {
    return translate('backendMessages.core.internalError', {
      detail: formatBackendMessageInternal(coreInternalMatch[1], translate, depth + 1),
    });
  }

  const ipcStatus = trimmed.match(/^(等待 IPC 响应超时|IPC 连接已断开)(?:[：:]\s*([\s\S]+))?$/);
  if (ipcStatus) {
    const key = ipcStatus[1] === 'IPC 连接已断开' ? 'disconnected' : 'timeout';
    const label = translate('backendMessages.ipc.' + key);
    const detail = ipcStatus[2]?.replace(/ 发送超时$/, ' (' + translate('backendMessages.ipc.sendTimeout') + ')');
    return detail ? label + ': ' + detail : label;
  }

  const ipcConnectMatch = trimmed.match(/^连接 IPC 服务器失败[：:]\s*(.+)$/);
  if (ipcConnectMatch) {
    return translate('backendMessages.ipc.connectFailed', { detail: ipcConnectMatch[1] });
  }

  const ipcSendMatch = trimmed.match(/^发送请求失败[：:]\s*(.+)$/);
  if (ipcSendMatch) {
    return translate('backendMessages.ipc.sendFailed', { detail: ipcSendMatch[1] });
  }

  // Device ready timeout with detail
  const readyTimeout = trimmed.match(/^就绪超时[：:]\s*([\s\S]+)$/);
  if (readyTimeout) {
    return translate('backendMessages.device.readyTimeoutWithDetail', {
      detail: formatBackendMessageInternal(readyTimeout[1], translate, depth + 1),
    });
  }

  // Flydigi compat enumerate error
  const flydigiEnumMatch = trimmed.match(/^枚举散热器设备节点失败[：:]\s*(.+)$/);
  if (flydigiEnumMatch) {
    return translate('backendMessages.flydigi.enumerateFailed', { detail: flydigiEnumMatch[1] });
  }

  // PawnIO installer messages
  const missingInstaller = trimmed.match(/^未找到 PawnIO 安装包，已尝试路径:\s*(.+)$/);
  if (missingInstaller) {
    return translate('backendMessages.pawnio.installerNotFound') + ': ' + missingInstaller[1];
  }
  const pawnTimeout = trimmed.match(/^PawnIO (卸载|安装)超时，请稍后检查驱动状态或手动运行 (.+)$/);
  if (pawnTimeout) {
    const key = pawnTimeout[1] === '安装' ? 'installTimeout' : 'uninstallTimeout';
    return translate('backendMessages.pawnio.' + key) + ': ' + pawnTimeout[2];
  }
  const pawnInstallFailMatch = trimmed.match(/^PawnIO 安装失败[：:]\s*(.+)$/);
  if (pawnInstallFailMatch) {
    return translate('backendMessages.pawnio.installFailed', { detail: pawnInstallFailMatch[1] });
  }
  const pawnRestartFailMatch = trimmed.match(/^RestartPawnIO 失败[：:]\s*(.+)$/);
  if (pawnRestartFailMatch) {
    return translate('backendMessages.pawnio.restartFailed', { detail: pawnRestartFailMatch[1] });
  }

  // Updater messages
  const publisherMismatch = trimmed.match(/^安装包的签名者与当前程序不一致: 安装包为 (.+)，当前程序为 (.+)$/);
  if (publisherMismatch) {
    return translate('backendMessages.update.publisherMismatch', { installer: publisherMismatch[1], current: publisherMismatch[2] });
  }
  const invalidSignature = trimmed.match(/^安装包没有有效的数字签名[：:]\s*([\s\S]+)$/);
  if (invalidSignature) {
    return translate('backendMessages.update.unsignedInstaller') + ': ' + invalidSignature[1];
  }
  const dlFailMatch = trimmed.match(/^下载失败[：:]\s*(.+)$/);
  if (dlFailMatch) {
    return translate('backendMessages.update.downloadFailed', { detail: dlFailMatch[1] });
  }
  const dlInterruptMatch = trimmed.match(/^下载中断[：:]\s*(.+)$/);
  if (dlInterruptMatch) {
    return translate('backendMessages.update.downloadInterrupted', { detail: dlInterruptMatch[1] });
  }

  return raw;
}

export function formatBackendMessage(message?: string | null, t?: TFunction): string {
  if (!message) {
    return '';
  }
  return formatBackendMessageInternal(message, resolveTranslator(t), 0);
}

export function formatStoreMessage(message: StoreMessage | null, t: TFunction): string | null {
  if (message === null) return null;
  if (typeof message === 'string') return formatBackendMessage(message, t);
  if ('key' in message) return t(message.key);

  const raw = message.coreError.trim();
  if (!raw) return t('deviceStatus.hero.coreUnavailable');
  const detail = formatBackendMessage(raw, t);
  return coreUnavailable.test(raw) ? detail : t('store.coreService.unavailableWithDetail', { detail });
}

export function formatBackendError(error: unknown, t?: TFunction): string {
  const raw = error instanceof Error ? error.message : String(error ?? '');
  return formatBackendMessage(raw, t);
}
