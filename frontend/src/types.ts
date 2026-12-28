export type ThemeMode = 'system' | 'dark' | 'light';
export type ViewMode = 'terminal' | 'binary' | 'charts';
export type ParityMode = 'none' | 'odd' | 'even' | 'mark' | 'space';
export type StopBitsMode = '1' | '1.5' | '2';
export type FlowControlMode = 'none' | 'rtscts' | 'xonxoff';
export type LineEndingMode = 'lf' | 'crlf' | 'cr' | 'none';
export type TimestampMode = 'wall' | 'delta';
export type FrameMode = 'stream' | 'timeout' | 'delimiter';
export type BinaryTxFormat = 'hex' | 'dec' | 'bin' | 'escape';
export type ChecksumMode = 'none' | 'sum8' | 'xor8' | 'crc8' | 'crc16_modbus' | 'crc16_ccitt' | 'crc32';
export type ParserFormat = 'auto' | 'csv' | 'tsv' | 'semicolon' | 'pipe' | 'whitespace' | 'custom' | 'json' | 'kv';
export type ChartType = 'line' | 'area' | 'scatter' | 'bar';
export type ChartLayoutMode = 'overlay' | 'stacked';

export interface PortInfo {
  name: string;
  key: string;
  isUsb: boolean;
  isVirtual: boolean;
  vid: string;
  pid: string;
  serialNumber: string;
  manufacturer: string;
  product: string;
  interface: string;
  displayName: string;
  driver: string;
  usbPath: string;
  byIdPath: string;
  vendorName: string;
  productName: string;
}

export interface WindowSettings {
  width: number;
  height: number;
  x: number;
  y: number;
  hasPosition: boolean;
  maximized: boolean;
}

export interface UISettings {
  theme: ThemeMode;
  sidebarWidth: number;
  selectedPortKey: string;
  activeView: ViewMode;
  splitView: boolean;
  splitRatio: number;
  showSystemPorts: boolean;
  demoPortEnabled: boolean;
  portFilter: string;
}

export interface SerialConfig {
  baudRate: number;
  customBaudRate: number;
  dataBits: number;
  parity: ParityMode;
  stopBits: StopBitsMode;
  flowControl: FlowControlMode;
  dtr: boolean;
  rts: boolean;
  autoReconnect: boolean;
}

export interface TerminalConfig {
  lineEnding: LineEndingMode;
  localEcho: boolean;
  showTimestamps: boolean;
  timestampMode: TimestampMode;
  wordWrap: boolean;
  autoScroll: boolean;
  ansiColors: boolean;
  showControlChars: boolean;
  rawKeyMode: boolean;
  directTyping: boolean;
  fontSize: number;
  maxLines: number;
  commandHistory: string[];
  repeatEnabled: boolean;
  repeatIntervalMs: number;
}

export interface PacketPreset {
  id: string;
  name: string;
  format: BinaryTxFormat;
  payload: string;
  checksumMode: ChecksumMode;
  description: string;
}

export interface BinaryConfig {
  bytesPerRow: number;
  frameMode: FrameMode;
  frameTimeoutMs: number;
  frameDelimiterHex: string;
  txFormat: BinaryTxFormat;
  checksumMode: ChecksumMode;
  packets: PacketPreset[];
}

export interface ChartConfig {
  enabled: boolean;
  parserFormat: ParserFormat;
  customDelimiter: string;
  linePrefixFilter: string;
  hasHeader: boolean;
  customHeaders: string[];
  chartType: ChartType;
  layoutMode: ChartLayoutMode;
  xAxisField: string;
  windowSize: number;
  hiddenSeries: string[];
  seriesColors: Record<string, string>;
  showGrid: boolean;
  showPoints: boolean;
  autoScaleY: boolean;
}

export interface PortProfile {
  serial: SerialConfig;
  terminal: TerminalConfig;
  binary: BinaryConfig;
  chart: ChartConfig;
}

export interface AppSettings {
  version: number;
  window: WindowSettings;
  ui: UISettings;
  defaults: PortProfile;
  ports: Record<string, PortProfile>;
  globalPackets: PacketPreset[];
}

export interface ModemStatus {
  cts: boolean;
  dsr: boolean;
  dcd: boolean;
  ri: boolean;
  dtr: boolean;
  rts: boolean;
}

export interface StatusSnapshot {
  portKey: string;
  portName: string;
  connected: boolean;
  reconnecting: boolean;
  error: string;
  serialConfig: SerialConfig;
  rxBytes: number;
  txBytes: number;
  rxRateBps: number;
  txRateBps: number;
  modem: ModemStatus;
}

export interface RawChunk {
  direction: 'rx' | 'tx';
  dataBase64: string;
  timestampMs: number;
}

export interface DataPoint {
  index: number;
  timestampMs: number;
  values: Record<string, number>;
  order: string[];
  raw: string;
  detectedFormat: string;
}

export interface SessionSnapshot {
  status: StatusSnapshot;
  chunks: RawChunk[];
  points: DataPoint[];
}

export interface DataBatchEvent {
  portKey: string;
  chunks: RawChunk[];
  rxBytes: number;
  txBytes: number;
}

export interface ChartBatchEvent {
  portKey: string;
  points: DataPoint[];
}
