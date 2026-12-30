export type ThemeMode = 'system' | 'dark' | 'light';
export type ViewMode = 'terminal' | 'binary' | 'charts' | 'firmware';
export type ResourceType = 'serial' | 'i2c';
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

export interface VirtualPortConfig {
  id: string;
  name: string;
  symlinkPath: string;
  targetKey: string;
  targetName: string;
  autoOpenTarget: boolean;
}

export interface VirtualPortInfo {
  id: string;
  name: string;
  key: string;
  osPath: string;
  symlinkPath: string;
  targetKey: string;
  targetName: string;
  autoOpenTarget: boolean;
  active: boolean;
  error: string;
  rxBytes: number;
  txBytes: number;
  mappedChildren: string[];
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
  selectedResourceType: ResourceType;
  selectedI2cKey: string;
  activeView: ViewMode;
  splitView: boolean;
  splitRatio: number;
  showSystemPorts: boolean;
  showDisplayI2c: boolean;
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

export interface FirmwareSegment {
  address: string;
  filePath: string;
}

export interface FirmwareConfig {
  boardId: string;
  backend: string;
  filePath: string;
  extraSegments: FirmwareSegment[];
  baudRate: number;
  address: string;
  eraseFlash: boolean;
  verify: boolean;
  touch1200: boolean;
  reconnectAfter: boolean;
  customCommand: string;
  toolPaths: Record<string, string>;
}

export interface I2CBusProfile {
  scanMode: string;
  startAddr: number;
  endAddr: number;
  targetAddr: number;
  forceSlave: boolean;
  txFormat: BinaryTxFormat;
  txPayload: string;
  readLen: number;
  dumpStart: number;
  dumpLen: number;
  pollIntervalMs: number;
}

export interface AppSettings {
  version: number;
  window: WindowSettings;
  ui: UISettings;
  defaults: PortProfile;
  ports: Record<string, PortProfile>;
  globalPackets: PacketPreset[];
  virtualPorts: VirtualPortConfig[];
  firmware: FirmwareConfig;
  i2c: Record<string, I2CBusProfile>;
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

// Firmware types
export interface BoardPreset {
  id: string;
  name: string;
  family: string;
  chipArg: string;
  backends: string[];
  defaultAddress: string;
  defaultBaud: number;
  fileExtensions: string[];
  usbVids: string[];
  notes: string;
}

export interface ToolStatus {
  id: string;
  name: string;
  available: boolean;
  path: string;
  version: string;
  majorVersion: number;
  builtin: boolean;
}

export interface UF2Drive {
  path: string;
  model: string;
  boardId: string;
  info: string;
}

export interface FlashRequest {
  boardId: string;
  backend: string;
  portName: string;
  uf2Drive: string;
  filePath: string;
  extraSegments: FirmwareSegment[];
  baudRate: number;
  address: string;
  eraseFlash: boolean;
  verify: boolean;
  touch1200: boolean;
  customCommand: string;
  toolPaths: Record<string, string>;
}

export interface FirmwareLogEvent {
  stream: 'stdout' | 'stderr' | 'info' | 'error';
  line: string;
}

export interface FirmwareProgressEvent {
  running: boolean;
  percent: number;
  stage: string;
  error: string;
  done: boolean;
}

// I2C types
export interface I2CKernelDevice {
  addr: number;
  hex: string;
  name: string;
  driver: string;
}

export interface I2CBusInfo {
  id: string;
  key: string;
  name: string;
  devPath: string;
  category: string;
  isVirtual: boolean;
  accessible: boolean;
  accessHint: string;
  vid: string;
  pid: string;
  manufacturer: string;
  product: string;
  capabilities: string[];
  kernelDevices: I2CKernelDevice[];
}

export interface I2CScannedDevice {
  addr: number;
  hex: string;
  status: 'found' | 'kernel_busy' | 'empty' | 'error';
  driver: string;
  candidates: string[];
  error: string;
}

export interface I2CScanResult {
  busId: string;
  mode: string;
  startAddr: number;
  endAddr: number;
  devices: I2CScannedDevice[];
  foundCount: number;
  busyCount: number;
  durationMs: number;
}

export interface I2CTransferRequest {
  busId: string;
  addr: number;
  op: 'write' | 'read' | 'write_read';
  writeHex: string;
  readLen: number;
  force: boolean;
}

export interface I2CTransferResult {
  busId: string;
  addr: number;
  op: string;
  written: number;
  readData: number[] | string;
  readHex: string;
  readAscii: string;
  durationUs: number;
  error: string;
}

export interface I2CRegisterDumpResult {
  busId: string;
  addr: number;
  startReg: number;
  count: number;
  data: number[] | string;
  hex: string;
  error: string;
}

export interface I2CSetupStatus {
  supported: boolean;
  hasAdapters: boolean;
  moduleLoaded: boolean;
  hasAnyDevNode: boolean;
  anyAccessible: boolean;
  allAccessible: boolean;
  needsModprobe: boolean;
  needsPermissions: boolean;
  currentUser: string;
  recommendedGroup: string;
  userInGroup: boolean;
  hasPkexec: boolean;
  isNixOS: boolean;
  etcUdevWritable: boolean;
  etcModulesLoadWritable: boolean;
  targetRulesPath: string;
  ruleContent: string;
  modulesLoadPath: string;
  nixOSSnippet: string;
  modprobeCommand: string;
  fullCommandPreview: string;
}

export interface I2CSetupRequest {
  loadModule: boolean;
  installUdevRule: boolean;
  persistModule: boolean;
}

export interface I2CSetupResult {
  applied: boolean;
  cancelled: boolean;
  message: string;
  rulesPath: string;
  persistent: boolean;
  buses: I2CBusInfo[];
}
