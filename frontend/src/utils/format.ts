export function formatTimestamp(tsMs: number): string {
  const d = new Date(tsMs);
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  const ss = String(d.getSeconds()).padStart(2, '0');
  const ms = String(d.getMilliseconds()).padStart(3, '0');
  return `${hh}:${mm}:${ss}.${ms}`;
}

export function formatDelta(tsMs: number, prevMs: number | null): string {
  if (prevMs === null) return '+0ms';
  const diff = Math.max(0, tsMs - prevMs);
  if (diff < 1000) return `+${diff}ms`;
  return `+${(diff / 1000).toFixed(3)}s`;
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(2)} MB`;
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

export function formatRate(bps: number): string {
  if (bps < 1024) return `${Math.round(bps)} B/s`;
  if (bps < 1024 * 1024) return `${(bps / 1024).toFixed(1)} KB/s`;
  return `${(bps / (1024 * 1024)).toFixed(2)} MB/s`;
}

export function formatAxisNumber(val: number): string {
  if (!Number.isFinite(val)) return '';
  if (val === 0) return '0';
  const abs = Math.abs(val);
  if (abs >= 1e7 || abs < 1e-4) return val.toExponential(2);
  if (abs >= 1000) return val.toFixed(1);
  if (abs >= 10) return val.toFixed(2);
  if (abs >= 0.1) return val.toFixed(3);
  return val.toFixed(4);
}

export function visualizeControlChars(text: string): string {
  return text
    .replace(/\r/g, '␍')
    .replace(/\n/g, '␊\n')
    .replace(/\t/g, '␉\t')
    .replace(/\0/g, '␀');
}

export interface ExportPoint {
  index: number;
  timestampMs: number;
  values: Record<string, number>;
}

export function pointsToCSV(points: ExportPoint[], seriesNames: string[]): string {
  const esc = (v: string) => (/[",\n\r]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v);
  const header = ['index', 'timestamp_iso', ...seriesNames].map(esc).join(',');
  const lines = [header];
  for (const pt of points) {
    const row = [
      String(pt.index),
      new Date(pt.timestampMs).toISOString(),
      ...seriesNames.map((s) => (s in pt.values ? String(pt.values[s]) : '')),
    ];
    lines.push(row.map(esc).join(','));
  }
  return lines.join('\n') + '\n';
}

export function pointsToJSONL(points: ExportPoint[]): string {
  return points
    .map((pt) => JSON.stringify({ index: pt.index, timestampMs: pt.timestampMs, ...pt.values }))
    .join('\n') + '\n';
}
