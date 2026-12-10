'use client';

import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import type Sortable from 'sortablejs';
import ConnectionRecoveryPanel from './ConnectionRecoveryPanel';
import SpinningFanIcon from './SpinningFanIcon';
// m + AppShell 里的 LazyMotion：动画特性异步加载，见 lib/motion-features.ts
import { m as motion } from 'framer-motion';
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  Bluetooth,
  CircleHelp,
  Cpu,
  Download,
  Zap,
  RotateCw,
  Fan,
  Gpu,
  Settings,
  ArrowDown,
  ArrowUp,
  Check,
  ChevronsDown,
  ChevronsUp,
  Gauge,
  GripVertical,
  Move,
  Power,
  RotateCcw,
  Sparkles,
} from 'lucide-react';
import * as types from '@go/types';
import { apiService } from '../services/api';
import { useTemperatureHistory } from '../hooks/useTemperatureHistory';
import { useWindowActive } from '../hooks/useWindowActive';
import { useAppStore } from '../store/app-store';
import { useShallow } from 'zustand/react/shallow';
import { clipHistoryToRecentWindow, downsampleHistoryPoints, HOME_CHART_WINDOW_MS, type TemperatureHistoryPoint } from '../lib/temperature-history';
import { getManualGearLabel, getReportedMaxRpm } from '../lib/manualGearPresets';
import { formatProfileName } from '../lib/profile-name';
import { formatBackendError, formatBackendMessage } from '../lib/backend-message';
import type { DeviceSettings } from '../types/app';
import { useTranslation } from 'react-i18next';
import {
  Button,
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuLabel,
  ContextMenuSeparator,
  ContextMenuTrigger,
  ToggleSwitch,
} from './ui/index';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import clsx from 'clsx';
import { toast } from 'sonner';

interface DeviceStatusProps {
  isConnected: boolean;
  deviceProductId: string | null;
  deviceModel: string | null;
  deviceSettings: DeviceSettings | null;
  config: types.AppConfig;
  coreServiceError?: string | null;
  onConnect: () => void;
  onDisconnect: () => void;
  onConfigChange: (config: types.AppConfig) => void;
  onOpenCurveEditor: () => void;
  onOpenHistoryDetails: () => void;
}

interface BridgeRuntimeStatus {
  state?: string;
  working?: boolean;
  ownsProcess?: boolean;
  pipeName?: string;
  transport?: string;
  lastError?: string;
}

/* ── 首页卡片顺序 ──

首页每张卡片都能拖动排序：拖拽由 SortableJS 实现，右键菜单（shadcn ContextMenu）提供
不用拖也能改顺序的等价操作。顺序只影响本机界面、不参与设备配置，因此存 localStorage
而不是 App 配置。
*/

type HomeCardId = 'hero' | 'cpu' | 'gpu' | 'fan' | 'runtime' | 'curve' | 'history';

const HOME_CARD_IDS: HomeCardId[] = ['hero', 'cpu', 'gpu', 'fan', 'runtime', 'curve', 'history'];
const HOME_CARD_ORDER_STORAGE_KEY = 'thrm.home.card-order';

const HOME_GRID_COLUMNS = 12;

/**
 * 每张卡片在 12 栅格里的默认宽度，保持与原布局一致：
 * 概览与运行详情整行，三张指标卡各占三分之一，曲线与历史 7:5。
 *
 * 这里（连同下面去掉 GPU 卡片时的变体）是"卡片有多宽"的唯一来源：既生成栅格类名，
 * 也用来把卡片按视觉行分组，免得改了宽度却忘了同步进场动画的分行。
 */
const HOME_CARD_COLUMNS: Record<HomeCardId, number> = {
  hero: 12,
  cpu: 4,
  gpu: 4,
  fan: 4,
  runtime: 12,
  curve: 7,
  history: 5,
};

/**
 * 停用 GPU 监测（没有独显、或混合显卡不想唤醒独显）时首页不渲染 GPU 卡片，
 * 同一行剩下的 CPU 与风扇两张卡各占一半，免得行尾空出三分之一。
 */
const HOME_CARD_COLUMNS_WITHOUT_GPU: Record<HomeCardId, number> = {
  ...HOME_CARD_COLUMNS,
  cpu: 6,
  fan: 6,
};

/** Tailwind 只能扫到字面量类名，所以列数到类名的映射必须逐条写出来。 */
const HOME_COLUMN_SPAN_CLASS: Record<number, string> = {
  4: 'md:col-span-4',
  5: 'md:col-span-5',
  6: 'md:col-span-6',
  7: 'md:col-span-7',
  12: 'md:col-span-12',
};

/**
 * 按 12 栅格的换行规则，算出每个栅格项落在第几行。
 *
 * 进场动画要以"行"为单位错开，而不是按卡片顺序：CPU/GPU/风扇三张卡并排在同一行，
 * 它们必须同时淡入，否则一行之内还会从左到右依次亮起，看着像在逐个加载。
 * 卡片顺序可由用户拖动调整，所以行的划分只能在运行时按当前顺序算。
 */
function homeGridRowIndexes(columns: number[]): number[] {
  const rows: number[] = [];
  let row = 0;
  let used = 0;

  for (const span of columns) {
    const width = Math.min(Math.max(span, 1), HOME_GRID_COLUMNS);
    // 放不下就换行；注意是"先换行再放"，与 CSS 栅格的自动放置一致。
    if (used > 0 && used + width > HOME_GRID_COLUMNS) {
      row += 1;
      used = 0;
    }
    rows.push(row);
    used += width;
    if (used >= HOME_GRID_COLUMNS) {
      row += 1;
      used = 0;
    }
  }

  return rows;
}

/** 行号越大延迟越久，但整段进场不应无限拉长，超过这一行之后不再继续延后。 */
const HOME_REVEAL_MAX_STEP = 4;

/**
 * 写在栅格项上的进场分组：--reveal-row 用于多列布局（同一行同时进场），
 * --reveal-index 用于窄到单列时（每项自成一行）。哪个生效由 globals.css 的断点决定。
 */
function homeRevealStyle(row: number, index: number): React.CSSProperties {
  return {
    ['--reveal-row' as string]: Math.min(row, HOME_REVEAL_MAX_STEP),
    ['--reveal-index' as string]: Math.min(index, HOME_REVEAL_MAX_STEP),
  } as React.CSSProperties;
}

function isHomeCardId(value: unknown): value is HomeCardId {
  return typeof value === 'string' && (HOME_CARD_IDS as string[]).includes(value);
}

function loadHomeCardOrder(): HomeCardId[] {
  if (typeof window === 'undefined') return [...HOME_CARD_IDS];
  try {
    const raw = window.localStorage.getItem(HOME_CARD_ORDER_STORAGE_KEY);
    if (!raw) return [...HOME_CARD_IDS];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [...HOME_CARD_IDS];

    const order: HomeCardId[] = [];
    for (const item of parsed) {
      if (isHomeCardId(item) && !order.includes(item)) order.push(item);
    }
    // 新版本新增的卡片补在末尾：旧记录不应让新卡片从首页消失。
    for (const id of HOME_CARD_IDS) {
      if (!order.includes(id)) order.push(id);
    }
    return order;
  } catch {
    return [...HOME_CARD_IDS];
  }
}

function saveHomeCardOrder(order: HomeCardId[]) {
  try {
    window.localStorage.setItem(HOME_CARD_ORDER_STORAGE_KEY, JSON.stringify(order));
  } catch {
    /* 隐私模式等禁用存储的场景下顺序只在本次会话生效 */
  }
}

interface HomeCardShellProps {
  id: HomeCardId;
  title: string;
  /** 在 12 栅格中占几列，取自 HOME_CARD_COLUMNS 或其去掉 GPU 卡片后的变体。 */
  columns: number;
  /** 该卡片所在的视觉行与线性序号，决定进场动画的延迟分组。 */
  revealRow: number;
  revealIndex: number;
  /** 排序模式是否已开启：只有开启后卡片才可拖动。 */
  sorting: boolean;
  canMoveEarlier: boolean;
  canMoveLater: boolean;
  onMove: (id: HomeCardId, action: 'earlier' | 'later' | 'first' | 'last') => void;
  onStartSorting: () => void;
  onStopSorting: () => void;
  onReset: () => void;
  children: React.ReactNode;
}

/**
 * HomeCardShell 给首页每张卡片套一层可排序外壳。
 *
 * 默认状态下这层外壳完全不拦事件、也不显示任何手柄，日常使用与没有排序功能时一样。
 * 需要调整位置时右键卡片 → "拖动排序"，此时整张卡片才变成可拖动，并把卡片内部的
 * 指针事件屏蔽掉，避免拖动时误触里面的开关和图表。
 */
function HomeCardShell({
  id,
  title,
  columns,
  revealRow,
  revealIndex,
  sorting,
  canMoveEarlier,
  canMoveLater,
  onMove,
  onStartSorting,
  onStopSorting,
  onReset,
  children,
}: HomeCardShellProps) {
  const { t } = useTranslation();

  return (
    <ContextMenu>
      <ContextMenuTrigger asChild>
        <div
          data-card-id={id}
          data-reveal-row=""
          style={homeRevealStyle(revealRow, revealIndex)}
          className={clsx(
            'relative min-w-0',
            HOME_COLUMN_SPAN_CLASS[columns],
            sorting && 'cursor-grab touch-none rounded-xl ring-2 ring-primary/35',
          )}
        >
          {/* h-full 必须留在这里：卡片内部用 h-full 撑满整行高度，
              少了这一层高度就会塌成内容高度，同一行的卡片高度参差不齐。 */}
          <div className={clsx('h-full', sorting && 'pointer-events-none select-none')}>{children}</div>

          {sorting && (
            <span className="pointer-events-none absolute right-2 top-2 z-20 inline-flex items-center gap-1 rounded-lg border border-primary/30 bg-primary/10 px-1.5 py-1 text-[11px] font-medium text-primary shadow-sm">
              <GripVertical className="size-3.5" />
              {title}
            </span>
          )}
        </div>
      </ContextMenuTrigger>

      <ContextMenuContent className="w-56">
        <ContextMenuLabel>{title}</ContextMenuLabel>
        <ContextMenuSeparator />
        {sorting ? (
          <ContextMenuItem onSelect={onStopSorting}>
            <Check />
            {t('deviceStatus.layout.stopSorting')}
          </ContextMenuItem>
        ) : (
          <ContextMenuItem onSelect={onStartSorting}>
            <Move />
            {t('deviceStatus.layout.startSorting')}
          </ContextMenuItem>
        )}
        <ContextMenuSeparator />
        <ContextMenuItem disabled={!canMoveEarlier} onSelect={() => onMove(id, 'earlier')}>
          <ArrowUp />
          {t('deviceStatus.layout.moveEarlier')}
        </ContextMenuItem>
        <ContextMenuItem disabled={!canMoveLater} onSelect={() => onMove(id, 'later')}>
          <ArrowDown />
          {t('deviceStatus.layout.moveLater')}
        </ContextMenuItem>
        <ContextMenuItem disabled={!canMoveEarlier} onSelect={() => onMove(id, 'first')}>
          <ChevronsUp />
          {t('deviceStatus.layout.moveFirst')}
        </ContextMenuItem>
        <ContextMenuItem disabled={!canMoveLater} onSelect={() => onMove(id, 'last')}>
          <ChevronsDown />
          {t('deviceStatus.layout.moveLast')}
        </ContextMenuItem>
        <ContextMenuSeparator />
        <ContextMenuItem onSelect={onReset}>
          <RotateCcw />
          {t('deviceStatus.layout.reset')}
        </ContextMenuItem>
      </ContextMenuContent>
    </ContextMenu>
  );
}

const getTempStatus = (temp: number) => {
  if (temp > 85) return { color: 'text-red-500', bg: 'bg-red-500', labelKey: 'deviceStatus.tempStatus.overheat' };
  if (temp > 75) return { color: 'text-orange-500', bg: 'bg-orange-500', labelKey: 'deviceStatus.tempStatus.high' };
  if (temp > 60) return { color: 'text-primary', bg: 'bg-primary', labelKey: 'deviceStatus.tempStatus.normal' };
  return { color: 'text-primary', bg: 'bg-primary', labelKey: 'deviceStatus.tempStatus.good' };
};

const getFanSpinDuration = (rpm?: number) => {
  if (!rpm || rpm <= 0) return 0;
  if (rpm >= 4200) return 0.45;
  if (rpm >= 3200) return 0.7;
  if (rpm >= 2200) return 1;
  return 1.35;
};

const getTranslatedWorkMode = (
  workMode: string | null | undefined,
  t: (key: string) => string,
) => {
  switch (workMode) {
    case '挡位工作模式':
      return t('controlPanel.overview.workModes.manual');
    case '自动模式(实时转速)':
      return t('controlPanel.overview.workModes.auto');
    default:
      return workMode || '--';
  }
};

const AnimatedTemperatureValue = memo(function AnimatedTemperatureValue({ temp, colorClass }: { temp: number | undefined; colorClass: string }) {
  return <span className={clsx('text-[28px] min-[1800px]:text-[36px] font-bold leading-none tabular-nums tracking-tight', colorClass)}>{temp ?? '--'}</span>;
});

const AnimatedRpmValue = memo(function AnimatedRpmValue({ rpm }: { rpm: number | undefined }) {
  return <span className="text-[28px] min-[1800px]:text-[36px] font-bold leading-none tabular-nums tracking-tight text-primary">{rpm ?? '--'}</span>;
});

interface SemiGaugeProps {
  /** 当前归一化进度 0~1 */
  value: number;
  /** 进度弧颜色，例如 "var(--primary)"、"#f97316" */
  color: string;
  /** 居中区域 — 数值 + 单位 */
  children?: React.ReactNode;
}

const SemiGauge = memo(function SemiGauge({ value, color, children }: SemiGaugeProps) {
  const r = 84;
  const cx = 100;
  const cy = 100;
  const arc = Math.PI * r;
  const safe = Math.max(0, Math.min(1, Number.isFinite(value) ? value : 0));
  const dashOffset = arc * (1 - safe);

  return (
    <div className="relative w-full max-w-60 min-[1800px]:max-w-70">
      <svg
        viewBox="0 0 200 116"
        className="block w-full"
        preserveAspectRatio="xMidYMid meet"
        aria-hidden="true"
      >
        {/* 背景轨道 */}
        <path
          d={`M ${cx - r} ${cy} A ${r} ${r} 0 0 1 ${cx + r} ${cy}`}
          fill="none"
          stroke="var(--muted)"
          strokeWidth="10"
          strokeLinecap="round"
        />
        {/* 进度弧 — 纯色，无滤镜 */}
        <path
          d={`M ${cx - r} ${cy} A ${r} ${r} 0 0 1 ${cx + r} ${cy}`}
          fill="none"
          stroke={color}
          strokeWidth="10"
          strokeLinecap="round"
          strokeDasharray={arc}
          strokeDashoffset={dashOffset}
          style={{ transition: 'stroke-dashoffset 600ms cubic-bezier(0.22, 1, 0.36, 1)' }}
        />
      </svg>
      {/* 居中区域 — 数值 + 单位 + 状态标签 全部塞进半圆几何中心略偏下 */}
      <div className="pointer-events-none absolute inset-x-0 top-[68%] -translate-y-1/2 flex flex-col items-center justify-center">
        {children}
      </div>
    </div>
  );
});

const MetricHeader = memo(function MetricHeader({
  icon,
  label,
}: {
  icon: React.ReactNode;
  label: string;
}) {
  return (
    <div className="mb-2 flex items-center justify-center">
      <div className="flex min-w-0 max-w-full items-center justify-center gap-2 text-[13px] min-[1800px]:text-sm font-medium text-muted-foreground">
        <span className="shrink-0">{icon}</span>
        <span className="shrink-0">{label}</span>
      </div>
    </div>
  );
});

const HardwareIdentitySummary = memo(function HardwareIdentitySummary({
  cpuModel,
  gpuModel,
}: {
  cpuModel: string | undefined;
  gpuModel: string | undefined;
}) {
  const items = useMemo(() => [
    { key: 'cpu', model: cpuModel?.trim(), icon: Cpu },
    { key: 'gpu', model: gpuModel?.trim(), icon: Gpu },
  ].filter((item) => item.model), [cpuModel, gpuModel]);

  if (items.length === 0) {
    return null;
  }

  return (
    <div className="flex min-w-0 flex-wrap items-center justify-end gap-2">
      {items.map((item) => {
        const Icon = item.icon;
        return (
          <Tooltip key={item.key}>
            <TooltipTrigger asChild>
              <div className="flex min-w-0 max-w-[18rem] items-center gap-1.5 rounded-full border border-border/70 bg-background/75 px-2.5 py-1 text-[11px] shadow-sm shadow-black/5 backdrop-blur-xl">
                <Icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                <span className="min-w-0 truncate text-foreground/85">{item.model}</span>
              </div>
            </TooltipTrigger>
            <TooltipContent>{item.model}</TooltipContent>
          </Tooltip>
        );
      })}
    </div>
  );
});

/* ── Memo sub-components to avoid parent re-renders ── */

// 温度状态 → 仪表盘弧色（CSS 变量 / 字面色值，避免依赖 Tailwind class）
const getTempArcColor = (temp: number) => {
  if (temp > 85) return '#ef4444';
  if (temp > 75) return '#f97316';
  return 'var(--primary)';
};

// "读取中…"前的呼吸点：与风扇图标一样，窗口失焦/不可见时暂停动画，免得透明窗口下合成器一直出帧。
// 单独成组件订阅焦点，切换焦点时不必重渲染整个仪表。
const LoadingPulseDot = memo(function LoadingPulseDot() {
  const windowActive = useWindowActive();
  return (
    <span
      className="inline-block h-1.5 w-1.5 animate-pulse rounded-full bg-muted-foreground/60"
      style={{ animationPlayState: windowActive ? 'running' : 'paused' }}
    />
  );
});

const TempGaugeDisplay = memo(function TempGaugeDisplay({
  temp,
  ready,
  laptopFanRpm = 0,
  unavailableHint,
  unavailableActionLabel,
  unavailableActionTooltip,
  onUnavailableAction,
  unavailableActionPending = false,
}: {
  temp: number | undefined;
  /** 后端首次推送有效温度后置为 true；之前显示占位避免误读 0 °C */
  ready: boolean;
  /** 笔记本内置风扇转速（仅 Uniwill/同方机型可读）；0 或不支持时不渲染 */
  laptopFanRpm?: number;
  /** 已确认这一路读不到温度时的说明（如本机没有可读温度的 GPU）；设置后不再显示"读取中…" */
  unavailableHint?: string;
  /** 读不到温度时给出的处理入口，例如一键停用这一路监测 */
  unavailableActionLabel?: string;
  unavailableActionTooltip?: string;
  onUnavailableAction?: () => void;
  unavailableActionPending?: boolean;
}) {
  const { t } = useTranslation();

  // 已确认读不到 → 与"读取中…"同样的灰色占位，但写明原因并给出处理按钮，
  // 免得用户对着一个永远不会结束的"读取中"干等。
  // 数值区整体是 pointer-events-none（不挡卡片右键菜单），按钮要单独打开指针事件。
  if (!ready && unavailableHint) {
    const actionButton = unavailableActionLabel && onUnavailableAction ? (
      <button
        type="button"
        disabled={unavailableActionPending}
        onClick={onUnavailableAction}
        className="pointer-events-auto mt-2 rounded-md border border-border/80 bg-background/80 px-2 py-1 text-[11px] font-medium leading-none text-foreground transition-colors hover:border-primary/40 hover:text-primary disabled:cursor-not-allowed disabled:opacity-60"
      >
        {unavailableActionLabel}
      </button>
    ) : null;

    return (
      <div className="flex h-full w-full max-w-[20rem] min-[1800px]:max-w-[22rem] flex-1 flex-col items-center justify-end">
        <SemiGauge value={0} color="var(--muted-foreground)">
          <div className="flex items-baseline gap-0.5">
            <span className="text-[28px] min-[1800px]:text-[36px] font-bold leading-none tabular-nums tracking-tight text-muted-foreground/70">--</span>
            <span className="text-xs font-medium text-muted-foreground/70">°C</span>
          </div>
          <span className="mt-1 text-[11px] leading-none text-muted-foreground">{unavailableHint}</span>
          {actionButton && unavailableActionTooltip ? (
            <Tooltip>
              <TooltipTrigger asChild>{actionButton}</TooltipTrigger>
              <TooltipContent className="max-w-72">{unavailableActionTooltip}</TooltipContent>
            </Tooltip>
          ) : actionButton}
        </SemiGauge>
      </div>
    );
  }

  // 未就绪 → 占位：灰色弧、"--"、"读取中…"，不进入正常状态色
  if (!ready) {
    return (
      <div className="flex h-full w-full max-w-[20rem] min-[1800px]:max-w-[22rem] flex-1 flex-col items-center justify-end">
        <SemiGauge value={0} color="var(--muted-foreground)">
          <div className="flex items-baseline gap-0.5">
            <span className="text-[28px] min-[1800px]:text-[36px] font-bold leading-none tabular-nums tracking-tight text-muted-foreground/70">--</span>
            <span className="text-xs font-medium text-muted-foreground/70">°C</span>
          </div>
          <span className="mt-1 inline-flex items-center gap-1 text-[11px] leading-none text-muted-foreground">
            <LoadingPulseDot />
            {t('deviceStatus.tempGauge.loading')}
          </span>
        </SemiGauge>
      </div>
    );
  }

  const status = getTempStatus(temp || 0);
  const ratio = Math.min(1, (temp || 0) / 100);
  const arcColor = getTempArcColor(temp || 0);
  return (
    <div className="flex h-full w-full max-w-[20rem] min-[1800px]:max-w-[22rem] flex-1 flex-col items-center justify-end">
      <SemiGauge value={ratio} color={arcColor}>
        <div className="flex items-baseline gap-0.5">
          <AnimatedTemperatureValue temp={temp} colorClass={status.color} />
          <span className="text-xs font-medium text-muted-foreground">°C</span>
        </div>
        {/* 支持读取本机风扇时，用转速替换状态文字（同一行位，高度不变）；不支持时保持状态文字 */}
        {laptopFanRpm > 0 ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="mt-1 inline-flex cursor-help items-center text-[11px] leading-none tabular-nums text-muted-foreground">
                {laptopFanRpm} RPM
              </span>
            </TooltipTrigger>
            <TooltipContent>
              {t('deviceStatus.metrics.laptopFanTooltip')}
            </TooltipContent>
          </Tooltip>
        ) : (
          <span className="mt-1 text-[11px] leading-none text-muted-foreground">{t(status.labelKey)}</span>
        )}
      </SemiGauge>
    </div>
  );
});

const FanRpmDisplay = memo(function FanRpmDisplay({
  currentRpm,
  targetRpm,
  setGear,
  isBs1,
  maxRpm,
}: {
  currentRpm: number | undefined;
  targetRpm: number | undefined;
  setGear: string | undefined;
  isBs1?: boolean;
  maxRpm: number;
}) {
  const { t } = useTranslation();
  const safeMax = maxRpm > 0 ? maxRpm : 4000;
  const ratio = Math.min(1, (currentRpm || 0) / safeMax);
  const subLabel = isBs1
    ? (getManualGearLabel(setGear) || '--')
    : t('deviceStatus.fan.targetSummary', { target: targetRpm ?? '--', gear: getManualGearLabel(setGear) || '--' });

  return (
    <div className="flex h-full w-full max-w-[20rem] min-[1800px]:max-w-[22rem] flex-1 flex-col items-center justify-end">
      <SemiGauge value={ratio} color="var(--primary)">
        <div className="flex items-baseline gap-0.5">
          <AnimatedRpmValue rpm={currentRpm} />
          <span className="text-[11px] font-medium text-muted-foreground">RPM</span>
        </div>
        <span className="mt-1 max-w-[11rem] truncate text-[11px] leading-none text-muted-foreground">
          {subLabel}
        </span>
      </SemiGauge>
    </div>
  );
});

const MiniFanCurveChart = memo(function MiniFanCurveChart({
  curve,
  currentTemp,
  onOpen,
}: {
  curve: types.FanCurvePoint[] | undefined;
  currentTemp: number | undefined;
  onOpen?: () => void;
}) {
  const { t } = useTranslation();
  const strokeColor = 'var(--chart-primary)';

  const geometry = useMemo(() => {
    const points = Array.isArray(curve)
      ? curve.filter((point) => typeof point.temperature === 'number' && typeof point.rpm === 'number')
      : [];
    const source = points.length > 0 ? points : [
      { temperature: 30, rpm: 600 },
      { temperature: 45, rpm: 1200 },
      { temperature: 60, rpm: 2300 },
      { temperature: 75, rpm: 3300 },
      { temperature: 95, rpm: 4000 },
    ];
    // 单遍扫描计算 min/max，避免旧实现 4 次 Math.min/Math.max(...source.map(...)) 重建临时数组。
    let minTemp = 30;
    let maxTemp = 100;
    let maxRpm = 4000;
    for (const p of source) {
      if (p.temperature < minTemp) minTemp = p.temperature;
      if (p.temperature > maxTemp) maxTemp = p.temperature;
      if (p.rpm > maxRpm) maxRpm = p.rpm;
    }
    const width = 520;
    const height = 146;
    const pad = { left: 44, right: 20, top: 14, bottom: 18 };
    const plotWidth = width - pad.left - pad.right;
    const plotHeight = height - pad.top - pad.bottom;
    const tempRange = Math.max(1, maxTemp - minTemp);
    const xForTemp = (temp: number) => pad.left + ((temp - minTemp) / tempRange) * plotWidth;
    const yForRpm = (rpm: number) => pad.top + plotHeight - (rpm / maxRpm) * plotHeight;
    const linePoints = source
      .map((point) => `${xForTemp(point.temperature).toFixed(1)},${yForRpm(point.rpm).toFixed(1)}`)
      .join(' ');
    const areaPoints = `${pad.left},${pad.top + plotHeight} ${linePoints} ${pad.left + plotWidth},${pad.top + plotHeight}`;
    const yTicks: number[] = [0, 1000, 2000, 3000, 4000].filter((tick) => tick <= maxRpm);
    return { width, height, pad, plotWidth, plotHeight, minTemp, maxTemp, maxRpm, xForTemp, yForRpm, linePoints, areaPoints, yTicks };
  }, [curve]);

  const { width, height, pad, plotWidth, plotHeight, minTemp, maxTemp, xForTemp, yForRpm, linePoints, areaPoints, yTicks } = geometry;

  const currentX = typeof currentTemp === 'number' && currentTemp > 0
    ? Math.max(pad.left, Math.min(pad.left + plotWidth, xForTemp(currentTemp)))
    : null;

  return (
    <button
      type="button"
      onClick={onOpen}
      className={clsx(
        'glacier-chart-card group flex h-full w-full flex-col rounded-xl border border-border bg-card p-3 text-left shadow-sm shadow-black/5',
        onOpen && 'cursor-pointer transition-colors hover:border-primary/35 hover:bg-primary/5 hover:shadow-md',
      )}
    >
      <div className="mb-2 flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <div className="text-xs font-semibold text-foreground">{t('deviceStatus.chart.fanCurve')}</div>
          </div>
          <div className="text-[11px] text-muted-foreground">RPM</div>
        </div>
        {onOpen && (
          <span className="inline-flex items-center gap-1 text-[11px] font-medium text-primary opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100">
            {t('deviceStatus.chart.openCurve')}
            <ArrowUpRight className="h-3 w-3" />
          </span>
        )}
      </div>
      <div className="glacier-chart-canvas aspect-[520/146] w-full overflow-hidden">
        <svg viewBox={`0 0 ${width} ${height}`} className="h-full w-full" preserveAspectRatio="xMidYMid meet" aria-hidden="true">
          {yTicks.map((tick) => {
            const y = yForRpm(tick);
            return (
              <g key={tick}>
                <line x1={pad.left} y1={y} x2={pad.left + plotWidth} y2={y} stroke="var(--chart-grid)" strokeWidth="1" />
                <text x={pad.left - 8} y={y + 4} textAnchor="end" fontSize="10" fill="var(--chart-tick)">{tick}</text>
              </g>
            );
          })}
          <polygon points={areaPoints} fill={strokeColor} opacity="0.14" />
          <polyline points={linePoints} fill="none" stroke={strokeColor} strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" />
          {currentX !== null && (
            <line x1={currentX} y1={pad.top} x2={currentX} y2={pad.top + plotHeight} stroke="var(--chart-temperature-indicator)" strokeWidth="1.5" strokeDasharray="4 4" opacity="0.9" />
          )}
          <text x={pad.left} y={height - 7} fontSize="10" fill="var(--chart-tick)">{minTemp}</text>
          <text x={pad.left + plotWidth} y={height - 7} textAnchor="end" fontSize="10" fill="var(--chart-tick)">{maxTemp} °C</text>
        </svg>
      </div>
    </button>
  );
});

const TemperatureHistoryPanel = memo(function TemperatureHistoryPanel({
  points: retainedPoints,
  enabled,
  source,
  onOpen,
}: {
  points: TemperatureHistoryPoint[];
  enabled: boolean;
  source: 'core' | 'session';
  onOpen?: () => void;
}) {
  const { t } = useTranslation();
  const sourceLabel = source === 'core' ? t('deviceStatus.history.source.core') : t('deviceStatus.history.source.session');
  // 首页这张图固定只画最近 1 小时，与详情页的后台保留时长（最长 24 小时）解耦。
  const points = useMemo(() => clipHistoryToRecentWindow(retainedPoints, HOME_CHART_WINDOW_MS), [retainedPoints]);
  const chart = useMemo(() => {
    const width = 520;
    const height = 168;
    const pad = { left: 8, right: 8, top: 10, bottom: 10 };
    const plotWidth = width - pad.left - pad.right;
    const plotHeight = height - pad.top - pad.bottom;
    let minTemp = 35;
    let maxTemp = 80;
    let maxFanRpm = 4000;

    for (const point of points) {
      if (point.cpuTemp > 0) {
        minTemp = Math.min(minTemp, point.cpuTemp);
        maxTemp = Math.max(maxTemp, point.cpuTemp);
      }
      if (point.gpuTemp > 0) {
        minTemp = Math.min(minTemp, point.gpuTemp);
        maxTemp = Math.max(maxTemp, point.gpuTemp);
      }
      if (point.fanRpm > 0) {
        maxFanRpm = Math.max(maxFanRpm, point.fanRpm);
      }
    }

    const minY = Math.max(0, Math.floor((minTemp - 6) / 5) * 5);
    const maxY = Math.min(110, Math.ceil((maxTemp + 6) / 5) * 5);
    const rangeY = Math.max(10, maxY - minY);
    // 迷你图宽度约 500px，超过 600 点后多余的路径段只增加渲染开销、不增加信息量。
    const drawPoints = downsampleHistoryPoints(points, 600);
    const minTs = drawPoints[0]?.timestamp ?? 0;
    const maxTs = drawPoints[drawPoints.length - 1]?.timestamp ?? minTs;
    const rangeTs = Math.max(1, maxTs - minTs);
    const xFor = (timestamp: number, index: number) => {
      if (drawPoints.length <= 1) return pad.left + plotWidth / 2;
      if (rangeTs <= 1 && drawPoints.length > 1) return pad.left + (index / Math.max(1, drawPoints.length - 1)) * plotWidth;
      return pad.left + ((timestamp - minTs) / rangeTs) * plotWidth;
    };
    const yForTemp = (temp: number) => pad.top + plotHeight - ((temp - minY) / rangeY) * plotHeight;
    const yForFan = (rpm: number) => pad.top + plotHeight - (rpm / Math.max(1, maxFanRpm)) * plotHeight;
    const buildPath = (selector: (point: TemperatureHistoryPoint) => number, projectY: (value: number) => number) => {
      let path = '';
      let started = false;
      drawPoints.forEach((point, index) => {
        const value = selector(point);
        if (value <= 0) {
          started = false;
          return;
        }
        path += `${started ? 'L' : 'M'} ${xFor(point.timestamp, index).toFixed(1)} ${projectY(value).toFixed(1)} `;
        started = true;
      });
      return path.trim();
    };

    return {
      width,
      height,
      pad,
      plotWidth,
      plotHeight,
      cpuPath: buildPath((point) => point.cpuTemp, yForTemp),
      gpuPath: buildPath((point) => point.gpuTemp, yForTemp),
      fanPath: buildPath((point) => point.fanRpm, yForFan),
      gridLines: [0.2, 0.5, 0.8],
    };
  }, [points]);
  const { width, height, pad, plotWidth, plotHeight, cpuPath, gpuPath, fanPath, gridLines } = chart;
  const handlePanelKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (!onOpen) return;
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      onOpen();
    }
  };

  return (
    <div
      role={onOpen ? 'button' : undefined}
      tabIndex={onOpen ? 0 : undefined}
      onClick={onOpen}
      onKeyDown={handlePanelKeyDown}
      className={clsx(
        'glacier-chart-card group flex h-full min-h-[239px] min-[1800px]:min-h-[288px] flex-col rounded-xl border border-border bg-card p-3 shadow-sm shadow-black/5',
        onOpen && 'cursor-pointer transition-colors hover:border-primary/35 hover:bg-primary/5 hover:shadow-md focus:outline-none focus-visible:ring-2 focus-visible:ring-primary/30',
      )}
    >
      <div className="mb-2 flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <div className="text-xs font-semibold text-foreground">{t('deviceStatus.history.title')}</div>
          <span className="rounded-full border border-border/70 bg-background/70 px-2 py-0.5 text-[10px] text-muted-foreground">{sourceLabel}</span>
          {onOpen && (
            <span className="inline-flex items-center gap-1 text-[11px] font-medium text-primary opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100">
              {t('deviceStatus.history.details')}
              <ArrowUpRight className="h-3 w-3" />
            </span>
          )}
        </div>
      </div>

      <div className="glacier-chart-canvas flex min-h-[163px] flex-1 overflow-hidden rounded-lg bg-muted/25 p-2.5">
        {points.length === 0 ? (
          <div className="flex h-full w-full items-center justify-center text-center text-[11px] leading-relaxed text-muted-foreground">
            {enabled ? t('deviceStatus.history.waiting') : t('deviceStatus.history.disabled')}
          </div>
        ) : points.length < 2 ? (
          <div className="flex h-full w-full items-center justify-center text-center text-[11px] leading-relaxed text-muted-foreground">
            {source === 'core' ? t('deviceStatus.history.singleSampleCore') : t('deviceStatus.history.singleSampleSession')}
          </div>
        ) : (
          <div className="h-full w-full overflow-hidden">
            <svg viewBox={`0 0 ${width} ${height}`} className="h-full w-full" preserveAspectRatio="none" aria-hidden="true">
            {gridLines.map((ratio) => {
              const y = pad.top + plotHeight * ratio;
              return (
                <g key={ratio}>
                  <line x1={pad.left} y1={y} x2={pad.left + plotWidth} y2={y} stroke="var(--chart-grid)" strokeWidth="1" opacity="0.7" />
                </g>
              );
            })}
            {cpuPath && <path d={cpuPath} fill="none" stroke="#2f6df6" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" />}
            {gpuPath && <path d={gpuPath} fill="none" stroke="#f97316" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" />}
            {fanPath && <path d={fanPath} fill="none" stroke="#10b981" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />}
            </svg>
          </div>
        )}
      </div>
    </div>
  );
});

/* ── 实时数值 ──

转速每秒最多推送 4 次、温度约 2 秒一次。这些数值由下面几个小组件各自订阅 store，
只刷新自己；首页主体只随连接状态、配置、告警等慢变化重渲染，不再每批遥测都重建整页卡片。 */

type HomeTempSource = 'max' | 'cpu' | 'gpu';
type HomeTelemetry = types.TemperatureData | null;

// 参考温度：跟随设置页“控温温度来源”(max/cpu/gpu)，无该路读数时回退到综合最高温。
const getHomeReferenceTemp = (temperature: HomeTelemetry, source: HomeTempSource) => {
  const cpu = temperature?.cpuTemp ?? 0;
  const gpu = temperature?.gpuTemp ?? 0;
  const max = temperature?.maxTemp ?? 0;
  if (source === 'cpu') return cpu > 0 ? cpu : max;
  if (source === 'gpu') return gpu > 0 ? gpu : max;
  return max;
};

const LiveTempGauge = memo(function LiveTempGauge({
  channel,
  ...gaugeProps
}: { channel: 'cpu' | 'gpu' } & Omit<React.ComponentProps<typeof TempGaugeDisplay>, 'temp' | 'ready' | 'laptopFanRpm'>) {
  const temp = useAppStore((state) => (channel === 'cpu' ? state.temperature?.cpuTemp : state.temperature?.gpuTemp));
  // 温度就绪判定：后端首次推送（updateTime > 0）且该路传感器读到非零值。
  const pushed = useAppStore((state) => (state.temperature?.updateTime ?? 0) > 0);
  // 笔记本内置风扇转速（机械革命等 Uniwill/同方机型）；本机不支持时恒为 0，对应角标隐藏。
  const laptopFanRpm = useAppStore((state) => (channel === 'cpu' ? state.temperature?.cpuFanRpm : state.temperature?.gpuFanRpm) ?? 0);
  return <TempGaugeDisplay {...gaugeProps} temp={temp} ready={pushed && (temp ?? 0) > 0} laptopFanRpm={laptopFanRpm} />;
});

const LiveFanSpinIcon = memo(function LiveFanSpinIcon({ className }: { className: string }) {
  const duration = useAppStore((state) => getFanSpinDuration(state.fanData?.currentRpm));
  return <SpinningFanIcon duration={duration} className={className} />;
});

const LiveFanRpmDisplay = memo(function LiveFanRpmDisplay({ isBs1, maxRpm }: { isBs1: boolean; maxRpm: number }) {
  const currentRpm = useAppStore((state) => state.fanData?.currentRpm);
  const targetRpm = useAppStore((state) => state.fanData?.targetRpm);
  const setGear = useAppStore((state) => state.fanData?.setGear);
  return <FanRpmDisplay currentRpm={currentRpm} targetRpm={targetRpm} setGear={setGear} isBs1={isBs1} maxRpm={maxRpm} />;
});

const LivePowerText = memo(function LivePowerText({ channel }: { channel: 'cpu' | 'gpu' }) {
  const text = useAppStore((state) => {
    const power = (channel === 'cpu' ? state.temperature?.cpuPower : state.temperature?.gpuPower) ?? 0;
    return power > 0 ? `${Math.round(power)}W` : '--';
  });
  return <>{text}</>;
});

const LiveMiniFanCurveChart = memo(function LiveMiniFanCurveChart({
  curve,
  tempSource,
  onOpen,
}: {
  curve: types.FanCurvePoint[] | undefined;
  tempSource: HomeTempSource;
  onOpen?: () => void;
}) {
  const currentTemp = useAppStore((state) => getHomeReferenceTemp(state.temperature, tempSource));
  return <MiniFanCurveChart curve={curve} currentTemp={currentTemp} onOpen={onOpen} />;
});

// 历史每 5 秒追加一个点，只有这张卡片需要跟着刷新，不必带动首页主体。
const LiveTemperatureHistoryPanel = memo(function LiveTemperatureHistoryPanel({ onOpen }: { onOpen?: () => void }) {
  const { points, enabled, source } = useTemperatureHistory();
  return <TemperatureHistoryPanel points={points} enabled={enabled} source={source} onOpen={onOpen} />;
});

// 首页主体用到的慢变化遥测：全是原始值或布尔，浅比较不变就不重渲染。
const selectHomeSlowTelemetry = (
  state: ReturnType<typeof useAppStore.getState>,
  tempSource: HomeTempSource,
  modeShowsLiveRpm: boolean,
) => {
  const temperature = state.temperature;
  const fanData = state.fanData;
  const tempPushed = (temperature?.updateTime ?? 0) > 0;
  return {
    cpuTempError: temperature?.cpuTempError?.trim() || '',
    bridgeOk: temperature?.bridgeOk,
    bridgeMessage: temperature?.bridgeMessage,
    tempPushed,
    gpuReady: tempPushed && (temperature?.gpuTemp ?? 0) > 0,
    gpuHasTemperatureSensor:
      (Array.isArray(temperature?.gpuSensors) && temperature.gpuSensors.length > 0) ||
      (Array.isArray(temperature?.gpuDevices) &&
        temperature.gpuDevices.some((device) => Array.isArray(device?.sensors) && device.sensors.length > 0)),
    referenceTempUnavailable: getHomeReferenceTemp(temperature, tempSource) <= 0,
    cpuModel: temperature?.cpuModel,
    gpuModel: temperature?.gpuModel,
    gearSettings: fanData?.gearSettings,
    maxGear: fanData?.maxGear,
    workMode: fanData?.workMode,
    // 只有"固定转速但没填转速"时模式说明才显示实时转速，其余时候不必随转速重渲染。
    modeRpm: modeShowsLiveRpm ? fanData?.currentRpm : undefined,
  };
};

/* ── Main component ── */

/** 桥接正常出数后 GPU 温度传感器清单持续为空多久，才认定本机没有可读温度的 GPU。 */
const GPU_ABSENT_CONFIRM_DELAY_MS = 8000;

export default function DeviceStatus({
  isConnected,
  deviceProductId,
  deviceModel,
  deviceSettings,
  config,
  coreServiceError,
  onConnect,
  onDisconnect,
  onConfigChange,
      onOpenCurveEditor,
      onOpenHistoryDetails,
}: DeviceStatusProps) {
  const { t } = useTranslation();
  const [bridgeWarningReady, setBridgeWarningReady] = useState(false);
  const [activeCurveProfile, setActiveCurveProfile] = useState<{ id: string; name: string } | null>(null);
  const [bridgeStatus, setBridgeStatus] = useState<BridgeRuntimeStatus | null>(null);
  // 历史快照照旧在首页挂载时就开始拉取（未连接时历史卡片不渲染，不能只靠它触发）。
  const ensureTemperatureHistoryLoaded = useAppStore((state) => state.ensureTemperatureHistoryLoaded);
  useEffect(() => {
    ensureTemperatureHistoryLoaded();
  }, [ensureTemperatureHistoryLoaded]);
  const [pawnIoReinstalling, setPawnIoReinstalling] = useState(false);
  const tempSource = (((config as any).tempSource as string) || 'max') as HomeTempSource;
  const modeShowsLiveRpm = !config.autoControl && !!config.customSpeedEnabled && !config.customSpeedRPM;
  const telemetry = useAppStore(useShallow(
    (state: ReturnType<typeof useAppStore.getState>) => selectHomeSlowTelemetry(state, tempSource, modeShowsLiveRpm),
  ));
  // CPU 读不到而 GPU 正常时 bridgeOk 仍为 true——控温靠 GPU 基准依然成立。
  // 但此时 CPU 显示为空必须给出原因和修复入口，否则用户只能看到一个没有任何
  // 解释的"无数据"。因此告警条对这两种情况都要出现。
  const cpuTempError = formatBackendMessage(telemetry.cpuTempError, t);
  const formattedBridgeMessage = formatBackendMessage(telemetry.bridgeMessage, t);
  const hasBridgeWarning = isConnected && (telemetry.bridgeOk === false || cpuTempError !== '');
  const warningMessage = telemetry.bridgeOk === false
    ? (formattedBridgeMessage || t('deviceStatus.bridgeWarning.default'))
    : cpuTempError;

  useEffect(() => {
    if (!hasBridgeWarning) {
      setBridgeWarningReady(false);
      return;
    }
    const timer = window.setTimeout(() => setBridgeWarningReady(true), 2000);
    return () => window.clearTimeout(timer);
  }, [hasBridgeWarning]);

  useEffect(() => {
    if (!hasBridgeWarning || !bridgeWarningReady) {
      setBridgeStatus(null);
      return;
    }

    let cancelled = false;
    const loadBridgeStatus = async () => {
      try {
        const status = await apiService.getBridgeProgramStatus();
        if (!cancelled) {
          setBridgeStatus((status || null) as BridgeRuntimeStatus | null);
        }
      } catch {
        if (!cancelled) {
          setBridgeStatus(null);
        }
      }
    };

    loadBridgeStatus();
    return () => {
      cancelled = true;
    };
  }, [bridgeWarningReady, hasBridgeWarning]);

  useEffect(() => {
    let cancelled = false;

    const loadActiveCurveProfile = async () => {
      try {
        const payload = await apiService.getFanCurveProfiles();
        const profiles = Array.isArray(payload?.profiles) ? payload.profiles : [];
        const preferredActiveId = ((config as any).activeFanCurveProfileId || payload?.activeId || profiles[0]?.id || '') as string;
        const activeProfile = profiles.find((p) => p.id === preferredActiveId) ?? profiles[0];
        if (!cancelled) {
          setActiveCurveProfile(activeProfile ? { id: activeProfile.id, name: activeProfile.name || '' } : null);
        }
      } catch {
        if (!cancelled) {
          setActiveCurveProfile(null);
        }
      }
    };

    loadActiveCurveProfile();
    return () => {
      cancelled = true;
    };
  }, [isConnected, (config as any).activeFanCurveProfileId]);

  const handleAutoControlChange = async (enabled: boolean) => {
    try {
      await apiService.setAutoControl(enabled);
      onConfigChange(types.AppConfig.createFrom({ ...config, autoControl: enabled }));
    } catch (err) {
      toast.error(formatBackendError(err, t));
    }
  };

  const normalizedProductId = deviceProductId?.trim().toUpperCase() ?? '';
  const isBs3Model = deviceModel === 'BS3' || normalizedProductId === '0X1003';
  const isBs3ProModel = deviceModel === 'BS3PRO' || normalizedProductId === '0X1004';
  const isBs2ProModel = deviceModel === 'BS2PRO' || normalizedProductId === '0X1002';
  const isProModel = isBs2ProModel || isBs3ProModel;
  const isBs2Model = deviceModel === 'BS2' || normalizedProductId === '0X1001';
  const isBs1Model = deviceModel === 'BS1';
  const deviceModelName = isBs1Model ? 'BS1' : isBs3ProModel ? 'BS3 PRO' : isBs3Model ? 'BS3' : isBs2ProModel ? 'BS2 PRO' : isBs2Model ? 'BS2' : t('deviceStatus.device.unknown');
  const deviceImageSrc = isBs1Model ? '/bs2.webp' : isBs2Model ? '/bs2.webp' : '/bs2pro.webp';
  const homeCurve = config.fanCurve;

  const modeTitle = config.autoControl ? t('deviceStatus.mode.smartControl') : config.customSpeedEnabled ? t('deviceStatus.mode.fixedSpeed') : t('deviceStatus.mode.manualStrategy');
  const modeDesc = config.autoControl
    ? t('deviceStatus.mode.smartDescription')
    : config.customSpeedEnabled
      ? t('deviceStatus.mode.fixedDescription', { rpm: config.customSpeedRPM || telemetry.modeRpm || '--' })
      : t('deviceStatus.mode.manualDescription');
  const activeCurveProfileDisplayName = activeCurveProfile ? formatProfileName(activeCurveProfile, t) : '';
  const modeDisplayTitle = activeCurveProfileDisplayName
    ? t('deviceStatus.mode.withProfile', { mode: modeTitle, profile: activeCurveProfileDisplayName })
    : modeTitle;
  const maxRpmInfo = useMemo(() => getReportedMaxRpm(telemetry.gearSettings, telemetry.maxGear), [telemetry.gearSettings, telemetry.maxGear]);
  const deviceExtremeRPM = deviceSettings?.gearRpmTable?.find((item) => item.label === 'extreme')?.rpm;
  const reportedMaxRpm = maxRpmInfo.rpm;
  const maxGearHighLevelRpm = (isBs1Model || isBs2Model || isBs3Model)
    ? 3300
    : reportedMaxRpm || deviceExtremeRPM;
  // 温度就绪判定：后端首次推送（updateTime > 0）且该路传感器读到非零值。
  // 单独按通路判 — 只有 GPU 没装独显时仍会保持 0，但 CPU 已就绪则只显示 GPU 占位。
  // CPU/GPU 卡片里的就绪判定由 LiveTempGauge 按同一规则自行计算。
  const tempPushed = telemetry.tempPushed;
  const gpuReady = telemetry.gpuReady;
  // 没有独显的机器（或混合显卡不想唤醒独显）会在设置里停用 GPU 监测：此后 GPU 读数恒为 0，
  // 首页与托盘同一规则，不再给 GPU 留卡片和功耗格，而不是摆一个永远读不到数的占位。
  const gpuMonitoringDisabled = !!(config as any).disableGpuMonitoring;
  // 监测开着、桥接也正常出数，却没有任何一块 GPU 带温度传感器：多半是没有独显、核显又不报温度
  // （Linux 上则是没有 NVIDIA 显卡）。这种状态不会自己好转，与其一直"读取中…"，
  // 不如说明原因并给出一键停用。桥接启动/故障期间 bridgeOk 为 false，那时的空清单不作数。
  const gpuHasTemperatureSensor = telemetry.gpuHasTemperatureSensor;
  const gpuLooksAbsent =
    isConnected && !gpuMonitoringDisabled && tempPushed && telemetry.bridgeOk !== false && !gpuReady && !gpuHasTemperatureSensor;
  const [gpuAbsentConfirmed, setGpuAbsentConfirmed] = useState(false);
  const [gpuMonitoringDisabling, setGpuMonitoringDisabling] = useState(false);

  // 持续一段时间仍是这样才下结论，避免桥接刚出第一帧、清单还没填上时就闪一下提示。
  useEffect(() => {
    if (!gpuLooksAbsent) {
      setGpuAbsentConfirmed(false);
      return;
    }
    const timer = window.setTimeout(() => setGpuAbsentConfirmed(true), GPU_ABSENT_CONFIRM_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [gpuLooksAbsent]);

  const handleDisableGpuMonitoring = useCallback(async () => {
    setGpuMonitoringDisabling(true);
    try {
      const newCfg = types.AppConfig.createFrom({ ...config, disableGpuMonitoring: true });
      await apiService.updateConfig(newCfg);
      onConfigChange(newCfg);
      // 卡片随即消失，要告诉用户去哪里改回来。
      toast.info(t('controlPanel.fan.gpuMonitoringDisabledToast'), {
        description: t('deviceStatus.gpuAbsent.disabledHint'),
      });
    } catch (err) {
      console.error('停用 GPU 监测失败:', err);
    } finally {
      setGpuMonitoringDisabling(false);
    }
  }, [config, onConfigChange, t]);
  // 参考温度（见 getHomeReferenceTemp）读不到时显示恢复引导；具体数值只有迷你曲线图用，由它自行订阅。
  const referenceTempUnavailable = telemetry.referenceTempUnavailable;
  const bridgeStateLabel = bridgeStatus?.state === 'running_owned'
    ? t('deviceStatus.bridgeState.runningOwned')
    : bridgeStatus?.state === 'attached'
      ? t('deviceStatus.bridgeState.attached')
      : bridgeStatus?.state === 'starting'
        ? t('deviceStatus.bridgeState.starting')
        : bridgeStatus?.state === 'degraded'
          ? t('deviceStatus.bridgeState.degraded')
          : bridgeStatus?.state === 'failed'
            ? t('deviceStatus.bridgeState.failed')
            : bridgeStatus?.state === 'stopping'
              ? t('deviceStatus.bridgeState.stopping')
              : bridgeStatus?.state === 'stopped'
                ? t('deviceStatus.bridgeState.stopped')
                : bridgeStatus?.state === 'not_started'
                  ? t('deviceStatus.bridgeState.notStarted')
                  : '';
  const maxRpmHint = isBs1Model
    ? t('deviceStatus.maxRpmHint.bs1')
    : maxGearHighLevelRpm === 5000
      ? t('deviceStatus.maxRpmHint.max5000')
      : maxGearHighLevelRpm === 4000
      ? t('deviceStatus.maxRpmHint.max4000')
      : maxGearHighLevelRpm === 3300
        ? t('deviceStatus.maxRpmHint.max3300')
        : maxGearHighLevelRpm === 2760
          ? t('deviceStatus.maxRpmHint.max2760')
          : maxRpmInfo.codeHex
            ? t('deviceStatus.maxRpmHint.unknownCode', { code: maxRpmInfo.codeHex })
            : t('deviceStatus.maxRpmHint.waiting');

  /* ── 首页卡片排序 ── */
  const [cardOrder, setCardOrder] = useState<HomeCardId[]>(HOME_CARD_IDS);
  // 排序模式默认关闭：不开启时栅格上没有任何拖拽实例，日常使用完全不受影响。
  const [sortingActive, setSortingActive] = useState(false);
  const gridRef = useRef<HTMLDivElement | null>(null);

  // 读 localStorage 放到挂载后：服务端渲染的首帧必须与客户端一致。
  useEffect(() => {
    setCardOrder(loadHomeCardOrder());
  }, []);

  useEffect(() => {
    if (!isConnected) setSortingActive(false);
  }, [isConnected]);

  // 排序模式下 Esc 退出，不必非得再右键一次。
  useEffect(() => {
    if (!sortingActive) return;
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setSortingActive(false);
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [sortingActive]);

  const commitCardOrder = useCallback((next: HomeCardId[]) => {
    setCardOrder(next);
    saveHomeCardOrder(next);
  }, []);

  // SortableJS 负责拖拽：它是直接把真实节点插到新位置，天然支持宽高不一样的卡片，
  // 不需要"把卡片互相平移到对方位置"那套预览，也就不会把栅格挪乱。
  // forceFallback 关掉原生 HTML5 拖放——WebView2 里原生拖放会和窗口拖动抢事件。
  // 库本身按需加载：排序模式很少打开，不必让首页主包带着它。
  useEffect(() => {
    const grid = gridRef.current;
    if (!sortingActive || !grid) return;

    let disposed = false;
    let sortable: Sortable | null = null;
    void import('sortablejs').then(({ default: SortableLib }) => {
      if (disposed) return;
      sortable = SortableLib.create(grid, {
        animation: 170,
        easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
        draggable: '[data-card-id]',
        forceFallback: true,
        fallbackOnBody: true,
        fallbackTolerance: 4,
        ghostClass: 'home-card-ghost',
        chosenClass: 'home-card-chosen',
        dragClass: 'home-card-dragging',
        onEnd: (event) => {
          const { item, from, oldIndex, newIndex } = event;
          if (oldIndex === undefined || newIndex === undefined || oldIndex === newIndex) return;

          // 先把 DOM 放回原位，顺序完全交给 React 按状态渲染，
          // 避免"库改过的 DOM"和"React 认为的 DOM"对不上。
          const cards = Array.from(from.children).filter(
            (child) => child instanceof HTMLElement && child.dataset.cardId,
          );
          from.removeChild(item);
          const anchor = cards.filter((card) => card !== item)[oldIndex] ?? null;
          from.insertBefore(item, anchor);

          setCardOrder((previous) => {
            const draggedId = (item as HTMLElement).dataset.cardId as HomeCardId | undefined;
            if (!draggedId) return previous;
            const visible = previous.filter((id) => cards.some((card) => (card as HTMLElement).dataset.cardId === id));
            const targetId = visible[newIndex];
            if (!targetId || targetId === draggedId) return previous;
            const next = previous.filter((id) => id !== draggedId);
            next.splice(next.indexOf(targetId) + (newIndex > oldIndex ? 1 : 0), 0, draggedId);
            saveHomeCardOrder(next);
            return next;
          });
        },
      });
    });

    return () => {
      disposed = true;
      sortable?.destroy();
    };
  }, [sortingActive]);

  const resetCardOrder = useCallback(() => {
    commitCardOrder([...HOME_CARD_IDS]);
  }, [commitCardOrder]);

  /* ── 首页卡片：顺序由用户拖动/右键菜单决定，条件不满足的卡片渲染为 null ── */
  const homeCards: Record<HomeCardId, React.ReactNode> = {
    hero: (
      <div className="glacier-hero-card relative overflow-hidden rounded-xl border border-border bg-card p-4 shadow-sm shadow-black/5 min-[1800px]:p-5">
        <div className="theme-thrm-only glacier-hero-art pointer-events-none absolute inset-y-0 right-0 hidden overflow-hidden md:block" aria-hidden="true">
          <img
            src="/theme/ice-operator-banner.webp"
            alt=""
            draggable={false}
            className="glacier-operator-art h-full w-full object-cover object-right opacity-[0.58] mix-blend-multiply"
          />
          <div className="absolute inset-0 bg-gradient-to-r from-card/80 via-card/25 to-transparent" />
          <div className="absolute inset-0 bg-gradient-to-b from-white/20 via-transparent to-card/30" />
        </div>
        <div className="theme-thrm-only glacier-hero-art-label pointer-events-none absolute top-3 hidden text-[10px] font-semibold uppercase tracking-[0.32em] text-primary/45 md:block" aria-hidden="true">
          AURORA AUX / GLACIER CORE
        </div>
        <div className="glacier-hero-content relative z-10 flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <div
              className="flex h-14 w-20 min-[1800px]:h-[68px] min-[1800px]:w-24 items-center justify-center overflow-hidden rounded-xl bg-muted/45 p-1.5"
            >
              <img
                src={deviceImageSrc}
                alt={t('deviceStatus.device.imageAlt', { model: deviceModelName })}
                className="h-full w-full object-contain"
                draggable={false}
              />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <span className="text-base min-[1800px]:text-lg font-semibold text-foreground">{deviceModelName}</span>
                {deviceSettings?.firmwareVersion && (
                  <span className="rounded-md bg-muted px-2 py-0.5 font-mono text-[10px] font-semibold text-muted-foreground">
                    FW {deviceSettings.firmwareVersion}
                  </span>
                )}
                <span
                  className={clsx(
                    'rounded-md px-2 py-0.5 text-[11px] font-semibold',
                    isConnected
                      ? 'bg-primary/10 text-primary'
                      : 'bg-red-500/10 text-red-500',
                  )}
                >
                  {isConnected ? t('deviceStatus.connectStatus.connected') : t('deviceStatus.connectStatus.offline')}
                </span>
              </div>
              {isConnected && (
                <div className="mt-1 flex items-center gap-1.5 text-xs text-muted-foreground">
                  {config.autoControl ? (
                    <Zap className="h-3 w-3 text-primary" />
                  ) : (
                    <Settings className="h-3 w-3" />
                  )}
                  <span>{t('deviceStatus.hero.modeLine', { mode: modeTitle, description: modeDesc })}</span>
                </div>
              )}
              {isConnected && deviceSettings?.firmwareVersion && (
                <div
                  className="mt-1 text-[11px] text-muted-foreground/80"
                  title={[
                    `Firmware: ${deviceSettings.firmwareVersion}`,
                    deviceSettings.deviceIdentifier ? `Device ID: ${deviceSettings.deviceIdentifier}` : '',
                    deviceSettings.configStateName ? `State: ${deviceSettings.configStateName} (${deviceSettings.configState || '--'})` : '',
                    deviceSettings.controllerCapabilityTier ? `Controller tier: ${deviceSettings.controllerCapabilityTier}` : '',
                    deviceSettings.identityMarker ? `Identity marker: ${deviceSettings.identityMarker}` : '',
                  ].filter(Boolean).join('\n')}
                >
                  {deviceSettings.deviceIdentifier ? `Device ID ${deviceSettings.deviceIdentifier}` : `Firmware ${deviceSettings.firmwareVersionRaw || deviceSettings.firmwareVersion}`}
                </div>
              )}
              {!isConnected && (
                <p className={clsx('mt-1 text-xs', coreServiceError ? 'text-destructive' : 'text-muted-foreground')}>
                  {coreServiceError ? t('deviceStatus.hero.coreUnavailable') : t('deviceStatus.hero.waitingBluetooth')}
                </p>
              )}
            </div>
          </div>

          <div className="glacier-hero-actions flex items-center gap-3">
            {isConnected && (
              <ToggleSwitch
                enabled={config.autoControl}
                onChange={handleAutoControlChange}
                label={t('deviceStatus.actions.smartControl')}
                size="md"
                color="blue"
              />
            )}
            <Button
              variant={isConnected ? 'secondary' : 'primary'}
              size="sm"
              onClick={isConnected ? onDisconnect : onConnect}
            >
              {isConnected ? t('deviceStatus.actions.disconnect') : t('deviceStatus.actions.connect')}
            </Button>
          </div>
        </div>
      </div>
    ),
    cpu: isConnected ? (
      <div className="glacier-metric-card flex h-full min-h-[155px] flex-col items-center rounded-xl border border-border bg-card px-5 py-3 shadow-sm shadow-black/5 transition-shadow hover:shadow-md hover:shadow-primary/10 md:min-h-[171px] min-[1800px]:min-h-[212px] min-[1800px]:px-7 min-[1800px]:py-5">
        <MetricHeader
          icon={<Cpu className="h-4 w-4" />}
          label={t('deviceStatus.metrics.cpuTemperature')}
        />
        {/* 核心明确报告 CPU 温度读不到时不再一直"读取中…"；原因与修复入口在告警条里，跟它同时出现。 */}
        <LiveTempGauge
          channel="cpu"
          unavailableHint={cpuTempError && bridgeWarningReady ? t('fanCurve.history.summary.noCpuTemperature') : undefined}
        />
      </div>
    ) : null,
    gpu: isConnected && !gpuMonitoringDisabled ? (
      <div className="glacier-metric-card flex h-full min-h-[155px] flex-col items-center rounded-xl border border-border bg-card px-5 py-3 shadow-sm shadow-black/5 transition-shadow hover:shadow-md hover:shadow-primary/10 md:min-h-[171px] min-[1800px]:min-h-[212px] min-[1800px]:px-7 min-[1800px]:py-5">
        <MetricHeader
          icon={<Gpu className="h-4 w-4" />}
          label={t('deviceStatus.metrics.gpuTemperature')}
        />
        <LiveTempGauge
          channel="gpu"
          unavailableHint={gpuAbsentConfirmed ? t('deviceStatus.gpuAbsent.hint') : undefined}
          unavailableActionLabel={t('deviceStatus.gpuAbsent.action')}
          unavailableActionTooltip={t('deviceStatus.gpuAbsent.actionTooltip')}
          onUnavailableAction={handleDisableGpuMonitoring}
          unavailableActionPending={gpuMonitoringDisabling}
        />
      </div>
    ) : null,
    fan: isConnected ? (
      <div className="glacier-metric-card flex h-full min-h-[155px] flex-col items-center rounded-xl border border-border bg-card px-5 py-3 shadow-sm shadow-black/5 transition-shadow hover:shadow-md hover:shadow-primary/10 md:min-h-[171px] min-[1800px]:min-h-[212px] min-[1800px]:px-7 min-[1800px]:py-5">
        <MetricHeader
          icon={(
            <LiveFanSpinIcon className="h-4 w-4" />
          )}
          label={t('deviceStatus.metrics.fanRpm')}
        />
        <LiveFanRpmDisplay
          isBs1={isBs1Model}
          maxRpm={maxGearHighLevelRpm || 4000}
        />
      </div>
    ) : null,
    runtime: isConnected ? (
        <motion.div
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          transition={{ delay: 0.15, duration: 0.3 }}
          className="glacier-control-card rounded-xl border border-border bg-card p-3 shadow-sm shadow-black/5"
        >
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2 px-1">
            <div className="flex items-center gap-2">
              <Gauge className="h-4 w-4 text-muted-foreground" />
              <h3 className="text-xs font-semibold text-muted-foreground">
                {t('deviceStatus.controlProtection')}
              </h3>
            </div>
            {/* 停用 GPU 监测后核心会清空 gpuModel，但 GUI 合并推送时把空值当"未变化"沿用上一帧，这里要自己挡掉。 */}
            <HardwareIdentitySummary
              cpuModel={telemetry.cpuModel}
              gpuModel={gpuMonitoringDisabled ? undefined : telemetry.gpuModel}
            />
          </div>

          <div className={clsx('grid grid-cols-2 gap-2.5', gpuMonitoringDisabled ? 'min-[560px]:grid-cols-4' : 'min-[560px]:grid-cols-5')}>
            <div className="glacier-stat-tile rounded-xl border border-border bg-background/55 p-3 min-[1800px]:p-4">
              <div className="mb-1 flex items-center gap-1.5 text-xs text-muted-foreground">
                <Sparkles className="h-3.5 w-3.5" />
                {t('deviceStatus.stats.controlMode')}
              </div>
              <div
                className={clsx('truncate text-sm font-semibold', config.autoControl ? 'text-primary' : 'text-amber-600 dark:text-amber-400')}
                title={modeDisplayTitle}
              >
                {modeDisplayTitle}
              </div>
            </div>

            <div className="glacier-stat-tile group rounded-xl border border-border bg-background/55 p-3 min-[1800px]:p-4">
              <div className="mb-1 flex items-center justify-between gap-2 text-xs text-muted-foreground">
                <div className="flex items-center gap-1.5">
                  <Power className="h-3.5 w-3.5" />
                  {t('deviceStatus.stats.maxRpm')}
                </div>
                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      className="inline-flex h-4 w-4 items-center justify-center rounded text-muted-foreground/80 opacity-0 transition-opacity hover:text-foreground group-hover:opacity-100"
                      aria-label={t('deviceStatus.stats.maxRpmHintAria')}
                    >
                      <CircleHelp className="h-3.5 w-3.5" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent>{maxRpmHint}</TooltipContent>
                </Tooltip>
              </div>
              <div className="text-sm font-semibold">
                {maxGearHighLevelRpm
                  ? `${maxGearHighLevelRpm} RPM`
                  : maxRpmInfo.codeHex || '--'}
              </div>
            </div>

            <div className="glacier-stat-tile rounded-xl border border-border bg-background/55 p-3 min-[1800px]:p-4">
              <div className="mb-1 flex items-center gap-1.5 text-xs text-muted-foreground">
                <Fan className="h-3.5 w-3.5" />
                {t('deviceStatus.stats.workMode')}
              </div>
              <div className="text-sm font-semibold">{getTranslatedWorkMode(telemetry.workMode, t)}</div>
            </div>

            <div className="glacier-stat-tile rounded-xl border border-border bg-background/55 p-3 min-[1800px]:p-4">
              <div className="mb-1 flex items-center gap-1.5 text-xs text-muted-foreground">
                <Zap className="h-3.5 w-3.5" />
                {t('deviceStatus.stats.cpuPower')}
              </div>
              <div className="text-sm font-semibold tabular-nums"><LivePowerText channel="cpu" /></div>
            </div>

            {!gpuMonitoringDisabled && (
              <div className="glacier-stat-tile rounded-xl border border-border bg-background/55 p-3 min-[1800px]:p-4">
                <div className="mb-1 flex items-center gap-1.5 text-xs text-muted-foreground">
                  <Activity className="h-3.5 w-3.5" />
                  {t('deviceStatus.stats.gpuPower')}
                </div>
                <div className="text-sm font-semibold tabular-nums"><LivePowerText channel="gpu" /></div>
              </div>
            )}

          </div>

        </motion.div>
    ) : null,
    curve: isConnected ? (
      <LiveMiniFanCurveChart curve={homeCurve} tempSource={tempSource} onOpen={onOpenCurveEditor} />
    ) : null,
    history: isConnected ? (
      <LiveTemperatureHistoryPanel onOpen={onOpenHistoryDetails} />
    ) : null,
  };

  const connectionGuides = (
    <>
      {/* ── Connection guide (centered in the empty area while offline) ── */}
      {!isConnected && (
        <div className="flex min-h-[56vh] items-center justify-center px-1 py-2">
          <ConnectionRecoveryPanel
            connected={false}
            coreError={coreServiceError}
            onRetry={onConnect}
          />
        </div>
      )}

      {/* ── Recovery guide while connected but core/temperature has issues ── */}
      {isConnected && (!!coreServiceError || (tempPushed && referenceTempUnavailable)) && (
        <ConnectionRecoveryPanel
          connected
          coreError={coreServiceError}
          temperatureUnavailable={tempPushed && referenceTempUnavailable}
          onRetry={onConnect}
        />
      )}
      {/* ── Bridge warning ── */}
      {bridgeWarningReady && (
        <motion.div
          initial={{ opacity: 0, height: 0 }}
          animate={{ opacity: 1, height: 'auto' }}
          className="overflow-hidden"
        >
          <div className="rounded-xl border border-amber-200 bg-amber-50/70 p-3 text-sm dark:border-amber-800/60 dark:bg-amber-900/20">
            <div className="flex items-start gap-2 text-amber-800 dark:text-amber-200">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              <div className="flex-1">
                <p>{warningMessage}</p>
                {bridgeStatus && (
                  <div className="mt-2 space-y-1 text-xs text-amber-700/90 dark:text-amber-200/80">
                    {bridgeStateLabel && (
                      <p>
                        {t('deviceStatus.bridgeWarning.stateLine', { state: bridgeStateLabel })}
                        {typeof bridgeStatus.ownsProcess === 'boolean' ? ` · ${bridgeStatus.ownsProcess ? t('deviceStatus.bridgeWarning.ownsProcess') : t('deviceStatus.bridgeWarning.sharedProcess')}` : ''}
                      </p>
                    )}
                    {bridgeStatus.transport && <p>{t('deviceStatus.bridgeWarning.transportLine', { transport: bridgeStatus.transport })}</p>}
                    {bridgeStatus.pipeName && <p>{t('deviceStatus.bridgeWarning.pipeLine', { pipe: bridgeStatus.pipeName })}</p>}
                    {bridgeStatus.lastError && bridgeStatus.lastError !== telemetry.bridgeMessage && (
                      <p>{t('deviceStatus.bridgeWarning.diagnosticsLine', { message: formatBackendMessage(bridgeStatus.lastError, t) })}</p>
                    )}
                  </div>
                )}
                <div className="mt-2 flex flex-wrap items-center gap-2">
                  <button
                    onClick={async () => {
                      try {
                        await apiService.restartPawnIO();
                      } catch { /* ignore */ }
                    }}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-amber-300 bg-amber-100 px-3 py-1.5 text-xs font-medium text-amber-900 transition-colors hover:bg-amber-200 dark:border-amber-700 dark:bg-amber-900/40 dark:text-amber-200 dark:hover:bg-amber-800/60"
                  >
                    <RotateCw className="h-3 w-3" />
                    {t('deviceStatus.bridgeWarning.reinitialize')}
                  </button>
                  {/* CPU 温度只能由 PawnIO 提供，没有替代来源。安装包随 THRM 分发，
                      因此把"重装"直接做成一次点击，而不是让用户自己去找下载页。 */}
                  <button
                    disabled={pawnIoReinstalling}
                    onClick={async () => {
                      setPawnIoReinstalling(true);
                      try {
                        await apiService.reinstallPawnIO();
                        await apiService.restartPawnIO();
                      } catch { /* 失败原因仍由告警文案与诊断行呈现 */ }
                      finally {
                        setPawnIoReinstalling(false);
                      }
                    }}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-amber-300 bg-amber-100 px-3 py-1.5 text-xs font-medium text-amber-900 transition-colors hover:bg-amber-200 disabled:cursor-not-allowed disabled:opacity-60 dark:border-amber-700 dark:bg-amber-900/40 dark:text-amber-200 dark:hover:bg-amber-800/60"
                  >
                    <Download className="h-3 w-3" />
                    {pawnIoReinstalling
                      ? t('deviceStatus.bridgeWarning.reinstallPawnIoRunning')
                      : t('deviceStatus.bridgeWarning.reinstallPawnIo')}
                  </button>
                </div>
              </div>
            </div>
          </div>
        </motion.div>
      )}
    </>
  );

  const visibleCards = cardOrder.filter((id) => homeCards[id] !== null);

  // 右键菜单里的移动按当前顺序整体挪一位，未渲染的卡片不参与：停用 GPU 监测后
  // GPU 卡片仍留在保存的顺序里，若把它也算一位，"后移一位"可能只是和一张看不见的卡换位，界面毫无变化。
  const moveCard = useCallback(
    (id: HomeCardId, action: 'earlier' | 'later' | 'first' | 'last') => {
      setCardOrder((previous) => {
        const visible = previous.filter((item) => visibleCards.includes(item));
        const from = visible.indexOf(id);
        if (from < 0) return previous;
        let to = from;
        switch (action) {
          case 'earlier':
            to = Math.max(0, from - 1);
            break;
          case 'later':
            to = Math.min(visible.length - 1, from + 1);
            break;
          case 'first':
            to = 0;
            break;
          case 'last':
            to = visible.length - 1;
            break;
        }
        if (to === from) return previous;
        // 与拖拽结束时同一套落位规则：前移放到目标卡之前，后移放到目标卡之后。
        const targetId = visible[to];
        const next = previous.filter((item) => item !== id);
        next.splice(next.indexOf(targetId) + (to > from ? 1 : 0), 0, id);
        saveHomeCardOrder(next);
        return next;
      });
    },
    [visibleCards],
  );

  const cardColumns = gpuMonitoringDisabled ? HOME_CARD_COLUMNS_WITHOUT_GPU : HOME_CARD_COLUMNS;
  // 三条引导都不显示时不要留一个空的栅格项，否则概览卡下面会多出一段空行。
  const showConnectionGuides =
    !isConnected || !!coreServiceError || (tempPushed && referenceTempUnavailable) || bridgeWarningReady;

  // 先把栅格项按渲染顺序摊平（卡片 + 跟在概览后面的连接引导），再按 12 栅格分行。
  // 引导块占满整行，所以它自成一行，不会把下一行的卡片挤到别的分组里去。
  const gridSlots = useMemo(() => {
    const slots: Array<{ id: HomeCardId; cardIndex: number } | { id: null; cardIndex: -1 }> = [];
    visibleCards.forEach((id, cardIndex) => {
      slots.push({ id, cardIndex });
      if (id === 'hero' && showConnectionGuides) slots.push({ id: null, cardIndex: -1 });
    });
    return slots;
  }, [visibleCards, showConnectionGuides]);

  const gridSlotRows = useMemo(
    () => homeGridRowIndexes(gridSlots.map((slot) => (slot.id === null ? HOME_GRID_COLUMNS : cardColumns[slot.id]))),
    [gridSlots, cardColumns],
  );

  return (
    <>
      <div
        ref={gridRef}
        className="grid grid-cols-1 items-stretch gap-3 md:grid-cols-12 min-[1800px]:gap-4"
      >
        {gridSlots.map((slot, slotIndex) => {
          const row = gridSlotRows[slotIndex] ?? 0;

          // 连接引导与桥接告警始终跟着设备概览走：它们描述的就是这张卡片的状态。
          // 没有 data-card-id，SortableJS 不会把它当成可拖动项。
          if (slot.id === null) {
            return (
              <div
                key="connection-guides"
                data-reveal-row=""
                style={homeRevealStyle(row, slotIndex)}
                className="flex flex-col gap-3 md:col-span-12 min-[1800px]:gap-4"
              >
                {connectionGuides}
              </div>
            );
          }

          return (
            <HomeCardShell
              key={slot.id}
              id={slot.id}
              title={t(`deviceStatus.layout.cards.${slot.id}`)}
              columns={cardColumns[slot.id]}
              revealRow={row}
              revealIndex={slotIndex}
              sorting={sortingActive}
              canMoveEarlier={slot.cardIndex > 0}
              canMoveLater={slot.cardIndex < visibleCards.length - 1}
              onMove={moveCard}
              onStartSorting={() => setSortingActive(true)}
              onStopSorting={() => setSortingActive(false)}
              onReset={resetCardOrder}
            >
              {homeCards[slot.id]}
            </HomeCardShell>
          );
        })}
      </div>

      {sortingActive &&
        typeof document !== 'undefined' &&
        createPortal(
          <div className="fixed bottom-5 left-1/2 z-90 flex -translate-x-1/2 items-center gap-3 rounded-2xl border border-border/80 bg-popover/98 px-3.5 py-2 text-xs text-muted-foreground shadow-xl shadow-black/10 backdrop-blur-xl">
            <GripVertical className="size-3.5 text-primary" />
            <span>{t('deviceStatus.layout.sortingHint')}</span>
            <Button variant="primary" size="sm" onClick={() => setSortingActive(false)} icon={<Check className="h-3.5 w-3.5" />}>
              {t('deviceStatus.layout.stopSorting')}
            </Button>
          </div>,
          document.body,
        )}
    </>
  );
}
