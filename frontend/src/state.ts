import { api } from './api';
import type {
  AppSettings,
  BoardPreset,
  DataPoint,
  I2CBusInfo,
  I2CBusProfile,
  PortInfo,
  PortProfile,
  RawChunk,
  StatusSnapshot,
  ThemeMode,
  ToolStatus,
  UF2Drive,
  VirtualPortInfo,
} from './types';
import { base64ToBytes } from './utils/binary';

export interface DecodedChunk {
  direction: 'rx' | 'tx';
  bytes: Uint8Array;
  timestampMs: number;
}

export interface PortRuntimeBuffer {
  chunks: DecodedChunk[];
  totalBytes: number;
  points: DataPoint[];
  lastRxAt: number;
  lastTxAt: number;
  detectedFormat: string;
}

const MAX_CLIENT_BYTES = 512 * 1024;
const MAX_CLIENT_POINTS = 10000;

export function cloneProfile(p: PortProfile): PortProfile {
  return {
    serial: { ...p.serial },
    terminal: { ...p.terminal, commandHistory: [...(p.terminal.commandHistory ?? [])] },
    binary: { ...p.binary, packets: (p.binary.packets ?? []).map((x) => ({ ...x })) },
    chart: {
      ...p.chart,
      customHeaders: [...(p.chart.customHeaders ?? [])],
      hiddenSeries: [...(p.chart.hiddenSeries ?? [])],
      seriesColors: { ...(p.chart.seriesColors ?? {}) },
    },
  };
}

export function defaultI2CBusProfile(): I2CBusProfile {
  return {
    scanMode: 'auto',
    startAddr: 0x03,
    endAddr: 0x77,
    targetAddr: 0x76,
    forceSlave: false,
    txFormat: 'hex',
    txPayload: 'D0',
    readLen: 1,
    dumpStart: 0,
    dumpLen: 256,
    pollIntervalMs: 1000,
  };
}

export function applyThemeMeta(theme: ThemeMode): void {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
  const value = theme === 'light' || theme === 'dark' ? theme : 'light dark';
  if (meta) {
    meta.content = value;
  }
  try {
    if (theme === 'light' || theme === 'dark') {
      localStorage.setItem('color-scheme', theme);
    } else {
      localStorage.removeItem('color-scheme');
    }
  } catch {
    // Ignore storage errors in restricted contexts.
  }
}

export function resolvedThemeIsDark(theme: ThemeMode): boolean {
  if (theme === 'dark') return true;
  if (theme === 'light') return false;
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

export class AppState {
  settings!: AppSettings;
  configPath = '';
  ports: PortInfo[] = [];
  virtualPorts: VirtualPortInfo[] = [];
  i2cBuses: I2CBusInfo[] = [];
  boardPresets: BoardPreset[] = [];
  flashTools: ToolStatus[] = [];
  uf2Drives: UF2Drive[] = [];
  statuses = new Map<string, StatusSnapshot>();
  buffers = new Map<string, PortRuntimeBuffer>();

  private saveTimer: number | null = null;
  private profileTimers = new Map<string, number>();

  get selectedPort(): PortInfo | null {
    const key = this.settings.ui.selectedPortKey;
    if (!key) return null;
    return this.ports.find((p) => p.key === key) ?? null;
  }

  get selectedVirtualPort(): VirtualPortInfo | null {
    const key = this.settings.ui.selectedPortKey;
    if (!key.startsWith('vport:')) return null;
    return this.virtualPorts.find((v) => v.key === key) ?? null;
  }

  get selectedI2CBus(): I2CBusInfo | null {
    const key = this.settings.ui.selectedI2cKey;
    if (!key) return null;
    return this.i2cBuses.find((b) => b.key === key) ?? null;
  }

  getProfile(portKey: string): PortProfile {
    if (!portKey) return cloneProfile(this.settings.defaults);
    if (!this.settings.ports[portKey]) {
      this.settings.ports[portKey] = cloneProfile(this.settings.defaults);
    }
    return this.settings.ports[portKey];
  }

  getI2CProfile(busKey: string): I2CBusProfile {
    if (!this.settings.i2c) {
      this.settings.i2c = {};
    }
    if (!this.settings.i2c[busKey]) {
      this.settings.i2c[busKey] = defaultI2CBusProfile();
    }
    return this.settings.i2c[busKey];
  }

  getStatus(portKey: string): StatusSnapshot | null {
    return this.statuses.get(portKey) ?? null;
  }

  getBuffer(portKey: string): PortRuntimeBuffer {
    let buf = this.buffers.get(portKey);
    if (!buf) {
      buf = { chunks: [], totalBytes: 0, points: [], lastRxAt: 0, lastTxAt: 0, detectedFormat: '' };
      this.buffers.set(portKey, buf);
    }
    return buf;
  }

  appendRawChunks(portKey: string, rawChunks: RawChunk[]): DecodedChunk[] {
    const buf = this.getBuffer(portKey);
    const decoded: DecodedChunk[] = [];
    for (const rc of rawChunks) {
      const bytes = base64ToBytes(rc.dataBase64);
      const item: DecodedChunk = { direction: rc.direction, bytes, timestampMs: rc.timestampMs };
      buf.chunks.push(item);
      buf.totalBytes += bytes.length;
      if (rc.direction === 'rx') buf.lastRxAt = Date.now();
      else buf.lastTxAt = Date.now();
      decoded.push(item);
    }
    while (buf.totalBytes > MAX_CLIENT_BYTES && buf.chunks.length > 1) {
      const removed = buf.chunks.shift()!;
      buf.totalBytes -= removed.bytes.length;
    }
    return decoded;
  }

  replaceBufferFromSnapshot(portKey: string, chunks: RawChunk[], points: DataPoint[]): PortRuntimeBuffer {
    const buf: PortRuntimeBuffer = {
      chunks: [],
      totalBytes: 0,
      points: points.slice(-MAX_CLIENT_POINTS),
      lastRxAt: 0,
      lastTxAt: 0,
      detectedFormat: points.length > 0 ? points[points.length - 1].detectedFormat : '',
    };
    this.buffers.set(portKey, buf);
    this.appendRawChunks(portKey, chunks);
    return buf;
  }

  appendChartPoints(portKey: string, pts: DataPoint[]): void {
    if (pts.length === 0) return;
    const buf = this.getBuffer(portKey);
    buf.points.push(...pts);
    if (buf.points.length > MAX_CLIENT_POINTS) {
      buf.points.splice(0, buf.points.length - MAX_CLIENT_POINTS);
    }
    const last = pts[pts.length - 1];
    if (last.detectedFormat) {
      buf.detectedFormat = last.detectedFormat;
    }
  }

  scheduleSaveSettings(immediate = false): void {
    if (this.saveTimer !== null) {
      window.clearTimeout(this.saveTimer);
      this.saveTimer = null;
    }
    if (immediate) {
      void api.saveSettings(this.settings);
      return;
    }
    this.saveTimer = window.setTimeout(() => {
      this.saveTimer = null;
      void api.saveSettings(this.settings);
    }, 250);
  }

  scheduleSaveProfile(portKey: string, immediate = false): void {
    if (!portKey) return;
    const existing = this.profileTimers.get(portKey);
    if (existing !== undefined) {
      window.clearTimeout(existing);
      this.profileTimers.delete(portKey);
    }
    const profile = this.getProfile(portKey);
    if (immediate) {
      void api.savePortProfile(portKey, profile);
      return;
    }
    const t = window.setTimeout(() => {
      this.profileTimers.delete(portKey);
      void api.savePortProfile(portKey, this.getProfile(portKey));
    }, 250);
    this.profileTimers.set(portKey, t);
  }

  flushAllSaves(): void {
    if (this.saveTimer !== null) {
      window.clearTimeout(this.saveTimer);
      this.saveTimer = null;
      void api.saveSettings(this.settings);
    }
    for (const [key, timer] of this.profileTimers.entries()) {
      window.clearTimeout(timer);
      this.profileTimers.delete(key);
      void api.savePortProfile(key, this.getProfile(key));
    }
  }
}
