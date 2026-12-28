import * as AppBindings from '../wailsjs/go/main/App';
import { config as WailsConfig } from '../wailsjs/go/models';
import { EventsOn } from '../wailsjs/runtime/runtime';
import type {
  AppSettings,
  ChartBatchEvent,
  ChartConfig,
  DataBatchEvent,
  DataPoint,
  PortInfo,
  PortProfile,
  SerialConfig,
  SessionSnapshot,
  StatusSnapshot,
} from './types';
import { base64ToBytes, bytesToBase64 } from './utils/binary';

export const api = {
  listPorts(): Promise<PortInfo[]> {
    return AppBindings.ListPorts() as Promise<PortInfo[]>;
  },

  setDemoPortEnabled(enabled: boolean): Promise<PortInfo[]> {
    return AppBindings.SetDemoPortEnabled(enabled) as Promise<PortInfo[]>;
  },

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

  sendText(portKey: string, text: string, lineEnding: string): Promise<void> {
    return AppBindings.SendText(portKey, text, lineEnding);
  },

  async sendBinary(portKey: string, format: string, payload: string, checksumMode: string): Promise<Uint8Array> {
    const raw = await AppBindings.SendBinary(portKey, format, payload, checksumMode);
    if (typeof raw === 'string') {
      return base64ToBytes(raw);
    }
    return new Uint8Array(raw ?? []);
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

  setDTR(portKey: string, state: boolean): Promise<void> {
    return AppBindings.SetDTR(portKey, state);
  },

  setRTS(portKey: string, state: boolean): Promise<void> {
    return AppBindings.SetRTS(portKey, state);
  },

  sendBreak(portKey: string, durationMs = 250): Promise<void> {
    return AppBindings.SendBreak(portKey, durationMs);
  },

  updateChartConfig(portKey: string, cfg: ChartConfig): Promise<DataPoint[]> {
    return AppBindings.UpdateChartConfig(portKey, WailsConfig.ChartConfig.createFrom(cfg)) as Promise<DataPoint[]>;
  },

  clearChartData(portKey: string): Promise<void> {
    return AppBindings.ClearChartData(portKey);
  },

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

  saveTextFile(defaultName: string, content: string): Promise<string> {
    return AppBindings.SaveTextFile(defaultName, content);
  },

  saveBinaryFile(defaultName: string, data: Uint8Array): Promise<string> {
    return AppBindings.SaveBinaryFile(defaultName, bytesToBase64(data));
  },

  onPortsUpdated(cb: (ports: PortInfo[]) => void): () => void {
    return EventsOn('ports:updated', cb);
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
};
