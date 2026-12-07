import { expect, test } from 'bun:test';
import { i18n } from './i18n';
import { formatBackendMessage, formatStoreMessage } from './backend-message';
import { formatProfileName } from './profile-name';
import en from '../locales/en-US/translation.json';
import ru from '../locales/ru-RU/translation.json';

i18n.addResourceBundle('en-US', 'translation', en);
i18n.addResourceBundle('ru-RU', 'translation', ru);
const enT = i18n.getFixedT('en-US');
const ruT = i18n.getFixedT('ru-RU');

test('Core recovery guidance keeps the platform executable and IPC request details across language changes', () => {
  const message = { coreError: '核心服务不可用：等待 IPC 响应超时: request=getStatus, timeout=12s。请检查 thrm-core 是否仍在安装目录中，或是否被安全软件隔离。' };
  for (const t of [enT, ruT]) {
    const result = formatStoreMessage(message, t);
    expect(result).toContain('thrm-core');
    expect(result).toContain('request=getStatus, timeout=12s');
    expect(result).toContain(t('backendMessages.ipc.timeout'));
    expect(result).not.toContain('.exe');
  }
});

test('localization retains hardware errors, installer paths and both signer names', () => {
  for (const [message, details] of [
    ['就绪超时: USB read failed', ['USB read failed']],
    ['未找到 PawnIO 安装包，已尝试路径: [C:\\Program Files\\THRM\\drivers]', ['C:\\Program Files\\THRM\\drivers']],
    ['PawnIO 安装超时，请稍后检查驱动状态或手动运行 D:\\THRM\\setup.exe', ['D:\\THRM\\setup.exe']],
    ['安装包的签名者与当前程序不一致: 安装包为 Alice，当前程序为 Bob', ['Alice', 'Bob']],
    ['未读取到有效的 CPU/GPU 温度；硬件监控信息: E001; device busy；PawnIO 服务检查失败: E002；CPU 温度依赖 PawnIO 驱动读取', ['E001; device busy', 'E002']],
  ]) {
    const result = formatBackendMessage(message, ruT);
    expect(result).not.toMatch(/\p{Script=Han}/u);
    for (const detail of details) expect(result).toContain(detail);
  }
  for (const raw of ['constructor', '__thrm_i18n__:unknown', 'third-party error']) {
    expect(formatStoreMessage(raw, enT)).toBe(raw);
  }
});

test('only the built-in default curve is translated', () => {
  expect(formatProfileName({ id: 'default', name: '默认' }, ruT)).toBe(ru.fanCurve.profiles.defaultName);
  expect(formatProfileName({ id: 'custom', name: '默认' }, ruT)).toBe('默认');
  expect(formatProfileName({ id: 'default', name: 'Quiet' }, ruT)).toBe('Quiet');
});
