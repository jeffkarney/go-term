import * as AppBindings from '../wailsjs/go/main/App';
import { config as WailsConfig, firmware as WailsFirmware, i2c as WailsI2C } from '../wailsjs/go/models';
import { EventsOn } from '../wailsjs/runtime/runtime';
import type {
  AppSettings,
  BoardPreset,
  ChartBatchEvent,
  ChartConfig,
  DataBatchEvent,
  DataPoint,
  FirmwareLogEvent,
  FirmwareProgressEvent,
  FlashRequest,
  I2CBusInfo,
  I2CRegisterDumpResult,
  I2CScanResult,
  I2CSetupRequest,
  I2CSetupResult,
  I2CSetupStatus,
  I2CTransferRequest,
  I2CTransferResult,
  PortInfo,
  PortProfile,
  SerialConfig,
  SessionSnapshot,
  StatusSnapshot,
  ToolStatus,
  UF2Drive,
  VirtualPortConfig,
  VirtualPortInfo,
} from './types';
import { base64ToBytes, bytesToBase64 } from './utils/binary';

export function decodeByteArray(raw: number[] | string | null | undefined): Uint8Array {
  if (!raw) return new Uint8Array();
  if (typeof raw === 'string') return base64ToBytes(raw);
  return new Uint8Array(raw);
}

export const api = {
  // Serial Ports
  listPorts(): Promise<PortInfo[]> {
    return AppBindings.ListPorts() as Promise<PortInfo[]>;
  },
  setDemoPortEnabled(enabled: boolean): Promise<PortInfo[]> {
    return AppBindings.SetDemoPortEnabled(enabled) as Promise<PortInfo[]>;
  },

  // Virtual Serial Ports
  listVirtualPorts(): Promise<VirtualPortInfo[]> {
    return AppBindings.ListVirtualPorts() as Promise<VirtualPortInfo[]>;
  },
  createVirtualPort(cfg: VirtualPortConfig): Promise<VirtualPortInfo> {
    return AppBindings.CreateVirtualPort(WailsConfig.VirtualPortConfig.createFrom(cfg)) as Promise<VirtualPortInfo>;
  },
  deleteVirtualPort(id: string): Promise<void> {
    return AppBindings.DeleteVirtualPort(id);
  },
  remapVirtualPort(id: string, targetKey: string, targetName: string, autoOpenTarget: boolean): Promise<VirtualPortInfo> {
    return AppBindings.RemapVirtualPort(id, targetKey, targetName, autoOpenTarget) as Promise<VirtualPortInfo>;
  },

  // Connections
  connect(portKey: string, portName: string, cfg: SerialConfig): Promise<StatusSnapshot> {
    return AppBindings.Connect(portKey, portName, WailsConfig.SerialConfig.createFrom(cfg)) as Promise<StatusSnapshot>;
  },
  disconnect(portKey: string): Promise<void> {
    return AppBindings.Disconnect(portKey);
  },
  updateSerialConfig(portKey: string, cfg: SerialConfig): Promise<void> {
    return AppBindings.UpdateSerialConfig(portKey, WailsConfig.SerialConfig.createFrom(cfg));
  },
  getSessionSnapshot(portKey: string): Promise<SessionSnapshot> {
    return AppBindings.GetSessionSnapshot(portKey) as Promise<SessionSnapshot>;
  },
  getAllSessionStatuses(): Promise<StatusSnapshot[]> {
    return AppBindings.GetAllSessionStatuses() as Promise<StatusSnapshot[]>;
  },

  // Data I/O
  sendText(portKey: string, text: string, lineEnding: string): Promise<void> {
    return AppBindings.SendText(portKey, text, lineEnding);
  },
  async sendBinary(portKey: string, format: string, payload: string, checksumMode: string): Promise<Uint8Array> {
    const raw = await AppBindings.SendBinary(portKey, format, payload, checksumMode);
    return decodeByteArray(raw);
  },
  sendRawBytes(portKey: string, data: Uint8Array): Promise<void> {
    return AppBindings.SendRawBytes(portKey, bytesToBase64(data));
  },
  sendBinaryFile(portKey: string): Promise<number> {
    return AppBindings.SendBinaryFile(portKey);
  },
  clearBuffer(portKey: string): Promise<void> {
    return AppBindings.ClearBuffer(portKey);
  },

  // Modem
  setDTR(portKey: string, state: boolean): Promise<void> {
    return AppBindings.SetDTR(portKey, state);
  },
  setRTS(portKey: string, state: boolean): Promise<void> {
    return AppBindings.SetRTS(portKey, state);
  },
  sendBreak(portKey: string, durationMs = 250): Promise<void> {
    return AppBindings.SendBreak(portKey, durationMs);
  },

  // Parser / Charts
  updateChartConfig(portKey: string, cfg: ChartConfig): Promise<DataPoint[]> {
    return AppBindings.UpdateChartConfig(portKey, WailsConfig.ChartConfig.createFrom(cfg)) as Promise<DataPoint[]>;
  },
  clearChartData(portKey: string): Promise<void> {
    return AppBindings.ClearChartData(portKey);
  },

  // Firmware Uploader
  listBoardPresets(): Promise<BoardPreset[]> {
    return AppBindings.ListBoardPresets() as Promise<BoardPreset[]>;
  },
  detectFlashTools(): Promise<ToolStatus[]> {
    return AppBindings.DetectFlashTools() as Promise<ToolStatus[]>;
  },
  detectUF2Drives(): Promise<UF2Drive[]> {
    return AppBindings.DetectUF2Drives() as Promise<UF2Drive[]>;
  },
  pickFirmwareFile(): Promise<string> {
    return AppBindings.PickFirmwareFile();
  },
  startFirmwareFlash(req: FlashRequest, reconnectAfter: boolean): Promise<void> {
    return AppBindings.StartFirmwareFlash(WailsFirmware.FlashRequest.createFrom(req), reconnectAfter);
  },
  cancelFirmwareFlash(): Promise<void> {
    return AppBindings.CancelFirmwareFlash();
  },
  detectTargetChip(req: FlashRequest): Promise<void> {
    return AppBindings.DetectTargetChip(WailsFirmware.FlashRequest.createFrom(req));
  },
  eraseTargetChip(req: FlashRequest): Promise<void> {
    return AppBindings.EraseTargetChip(WailsFirmware.FlashRequest.createFrom(req));
  },

  // I2C
  listI2CBuses(): Promise<I2CBusInfo[]> {
    return AppBindings.ListI2CBuses() as Promise<I2CBusInfo[]>;
  },
  getI2CSetupStatus(): Promise<I2CSetupStatus> {
    return AppBindings.GetI2CSetupStatus() as Promise<I2CSetupStatus>;
  },
  applyI2CSetup(req: I2CSetupRequest): Promise<I2CSetupResult> {
    return AppBindings.ApplyI2CSetup(WailsI2C.SetupRequest.createFrom(req)) as Promise<I2CSetupResult>;
  },
  scanI2CBus(busId: string, mode: string, startAddr: number, endAddr: number): Promise<I2CScanResult> {
    return AppBindings.ScanI2CBus(busId, mode, startAddr, endAddr) as Promise<I2CScanResult>;
  },
  i2cTransfer(req: I2CTransferRequest): Promise<I2CTransferResult> {
    return AppBindings.I2CTransfer(WailsI2C.TransferRequest.createFrom(req)) as Promise<I2CTransferResult>;
  },
  i2cDumpRegisters(busId: string, addr: number, startReg: number, count: number, force: boolean): Promise<I2CRegisterDumpResult> {
    return AppBindings.I2CDumpRegisters(busId, addr, startReg, count, force) as Promise<I2CRegisterDumpResult>;
  },

  // Settings
  getSettings(): Promise<AppSettings> {
    return AppBindings.GetSettings() as Promise<AppSettings>;
  },
  saveSettings(s: AppSettings): Promise<void> {
    return AppBindings.SaveSettings(WailsConfig.AppSettings.createFrom(s));
  },
  savePortProfile(portKey: string, p: PortProfile): Promise<void> {
    return AppBindings.SavePortProfile(portKey, WailsConfig.PortProfile.createFrom(p));
  },
  resetSettings(): Promise<AppSettings> {
    return AppBindings.ResetSettings() as Promise<AppSettings>;
  },
  getConfigPath(): Promise<string> {
    return AppBindings.GetConfigPath();
  },

  // Exports
  saveTextFile(defaultName: string, content: string): Promise<string> {
    return AppBindings.SaveTextFile(defaultName, content);
  },
  saveBinaryFile(defaultName: string, data: Uint8Array): Promise<string> {
    return AppBindings.SaveBinaryFile(defaultName, bytesToBase64(data));
  },

  // Events
  onPortsUpdated(cb: (ports: PortInfo[]) => void): () => void {
    return EventsOn('ports:updated', cb);
  },
  onVPortsUpdated(cb: (vports: VirtualPortInfo[]) => void): () => void {
    return EventsOn('vports:updated', cb);
  },
  onI2CUpdated(cb: (buses: I2CBusInfo[]) => void): () => void {
    return EventsOn('i2c:updated', cb);
  },
  onSerialData(cb: (ev: DataBatchEvent) => void): () => void {
    return EventsOn('serial:data', cb);
  },
  onSerialStatus(cb: (st: StatusSnapshot) => void): () => void {
    return EventsOn('serial:status', cb);
  },
  onSerialChart(cb: (ev: ChartBatchEvent) => void): () => void {
    return EventsOn('serial:chart', cb);
  },
  onFirmwareLog(cb: (ev: FirmwareLogEvent) => void): () => void {
    return EventsOn('firmware:log', cb);
  },
  onFirmwareProgress(cb: (ev: FirmwareProgressEvent) => void): () => void {
    return EventsOn('firmware:progress', cb);
  },
};
