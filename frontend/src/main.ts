import './styles/main.css';
import { api } from './api';
import { BinaryComponent } from './components/binary';
import { ChartsComponent } from './components/charts';
import { SettingsModalComponent } from './components/settingsModal';
import { SidebarComponent } from './components/sidebar';
import { TerminalComponent } from './components/terminal';
import { ToolbarComponent } from './components/toolbar';
import { AppState, applyThemeMeta } from './state';
import type { PortInfo, SerialConfig, ViewMode } from './types';

class GoTermApp {
  private readonly state = new AppState();
  private readonly root: HTMLElement;
  private readonly toastContainer: HTMLElement;
  private sidebar!: SidebarComponent;
  private toolbar!: ToolbarComponent;
  private terminal!: TerminalComponent;
  private binary!: BinaryComponent;
  private charts!: ChartsComponent;
  private settingsModal!: SettingsModalComponent;
  private workspaceBody!: HTMLElement;
  private emptyWorkspace!: HTMLElement;
  private splitResizer!: HTMLElement;

  constructor(root: HTMLElement) {
    this.root = root;
    this.toastContainer = document.createElement('div');
    this.toastContainer.className = 'toast-container';
  }

  async init(): Promise<void> {
    const [settings, configPath, ports, statuses] = await Promise.all([
      api.getSettings(),
      api.getConfigPath(),
      api.listPorts(),
      api.getAllSessionStatuses(),
    ]);

    this.state.settings = settings;
    this.state.configPath = configPath;
    this.state.ports = ports ?? [];
    for (const st of statuses ?? []) {
      this.state.statuses.set(st.portKey, st);
    }

    applyThemeMeta(settings.ui.theme);

    // React to OS theme changes while in system mode (do not clear stored override).
    window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
      if (this.state.settings.ui.theme === 'system') {
        this.charts?.requestDraw();
      }
    });

    this.buildShell();
    this.wireEvents();

    // Auto-select remembered port if available, else first port.
    const remembered = this.state.settings.ui.selectedPortKey;
    if (remembered && this.state.ports.some((p) => p.key === remembered)) {
      await this.selectPort(remembered, false);
    } else if (this.state.ports.length > 0) {
      await this.selectPort(this.state.ports[0].key, true);
    } else {
      this.renderAll();
    }

    window.addEventListener('beforeunload', () => this.state.flushAllSaves());
    window.addEventListener('keydown', (e) => this.handleGlobalShortcut(e));
  }

  private buildShell(): void {
    const shell = document.createElement('div');
    shell.className = 'app-shell';

    this.sidebar = new SidebarComponent(this.state, {
      onSelectPort: (p) => void this.selectPort(p.key, true),
      onRefresh: () => void this.refreshPorts(),
      onToggleShowSystem: (show) => {
        this.state.settings.ui.showSystemPorts = show;
        this.state.scheduleSaveSettings();
        this.sidebar.render();
      },
      onToggleDemoPort: (enabled) => void this.toggleDemoPort(enabled),
      onFilterChange: (filter) => {
        this.state.settings.ui.portFilter = filter;
        this.state.scheduleSaveSettings();
        this.sidebar.render();
      },
      onOpenSettings: () => this.settingsModal.open(),
    });

    const sidebarResizer = document.createElement('div');
    sidebarResizer.className = 'resizer-v';
    this.bindVerticalResizer(sidebarResizer);

    const mainPane = document.createElement('main');
    mainPane.className = 'main-pane';

    this.toolbar = new ToolbarComponent(this.state, {
      onToggleConnect: () => void this.toggleConnect(),
      onSerialConfigChange: (cfg) => void this.applySerialConfig(cfg),
      onSetDTR: (state) => void this.setDTR(state),
      onSetRTS: (state) => void this.setRTS(state),
      onSendBreak: () => void this.sendBreak(),
      onSelectView: (view) => this.selectView(view),
      onToggleSplit: () => this.toggleSplitView(),
      onDismissError: () => {
        const key = this.state.settings.ui.selectedPortKey;
        const st = this.state.statuses.get(key);
        if (st) {
          st.error = '';
          this.toolbar.render();
          this.sidebar.render();
        }
      },
    });

    this.emptyWorkspace = document.createElement('div');
    this.emptyWorkspace.className = 'empty-workspace';
    const emptyH = document.createElement('h2');
    emptyH.textContent = 'Select a serial port to begin';
    const emptyP = document.createElement('p');
    emptyP.textContent = 'Choose a device from the left column, or enable Demo Port to preview terminal, binary hex, and live charting.';
    this.emptyWorkspace.append(emptyH, emptyP);

    this.workspaceBody = document.createElement('div');
    this.workspaceBody.className = 'workspace-body';

    this.terminal = new TerminalComponent(this.state, {
      onConfigChange: (cfg) => {
        const key = this.state.settings.ui.selectedPortKey;
        if (!key) return;
        this.state.getProfile(key).terminal = cfg;
        this.state.scheduleSaveProfile(key);
      },
      onSendText: (text, lineEnding) => void this.sendText(text, lineEnding),
      onSendRaw: (data) => void this.sendRaw(data),
      onClear: () => void this.clearBuffer(),
      onSaveLog: (content) => void this.saveTextFile('go-term-log.txt', content),
    });

    this.splitResizer = document.createElement('div');
    this.splitResizer.className = 'resizer-h';
    this.splitResizer.hidden = true;
    this.bindHorizontalResizer(this.splitResizer);

    this.binary = new BinaryComponent(this.state, {
      onConfigChange: (cfg) => {
        const key = this.state.settings.ui.selectedPortKey;
        if (!key) return;
        this.state.getProfile(key).binary = cfg;
        this.state.scheduleSaveProfile(key);
      },
      onSendBinary: (fmt, payload, csum) => void this.sendBinary(fmt, payload, csum),
      onSendFile: () => void this.sendBinaryFile(),
      onExportRaw: (data) => void this.saveBinaryFile('go-term-capture.bin', data),
      onClear: () => void this.clearBuffer(),
    });

    this.charts = new ChartsComponent(this.state, {
      onConfigChange: (cfg, reparse) => {
        const key = this.state.settings.ui.selectedPortKey;
        if (!key) return;
        this.state.getProfile(key).chart = cfg;
        this.state.scheduleSaveProfile(key);
        if (reparse) {
          void api.updateChartConfig(key, cfg).then((pts) => {
            const buf = this.state.getBuffer(key);
            buf.points = pts ?? [];
            buf.detectedFormat = buf.points.length > 0 ? buf.points[buf.points.length - 1].detectedFormat : '';
            this.charts.requestDraw();
          });
        }
      },
      onClear: () => {
        const key = this.state.settings.ui.selectedPortKey;
        if (!key) return;
        this.state.getBuffer(key).points = [];
        void api.clearChartData(key);
      },
      onExportText: (name, content) => void this.saveTextFile(name, content),
      onExportPNG: (name, bytes) => void this.saveBinaryFile(name, bytes),
    });

    this.workspaceBody.append(this.terminal.el, this.splitResizer, this.binary.el, this.charts.el);

    this.settingsModal = new SettingsModalComponent(this.state, {
      onThemeChange: (theme) => {
        this.state.settings.ui.theme = theme;
        applyThemeMeta(theme);
        this.state.scheduleSaveSettings(true);
        this.charts.requestDraw();
      },
      onDefaultsChange: () => this.state.scheduleSaveSettings(),
      onResetAll: () => void this.resetAllSettings(),
    });

    mainPane.append(this.toolbar.el, this.emptyWorkspace, this.workspaceBody);
    shell.append(this.sidebar.el, sidebarResizer, mainPane, this.settingsModal.el, this.toastContainer);
    this.root.textContent = '';
    this.root.append(shell);
  }

  private wireEvents(): void {
    api.onPortsUpdated((ports) => {
      this.state.ports = ports ?? [];
      this.sidebar.render();
      this.toolbar.render();
      this.syncWorkspaceVisibility();
    });

    api.onSerialStatus((st) => {
      this.state.statuses.set(st.portKey, st);
      this.sidebar.render();
      if (st.portKey === this.state.settings.ui.selectedPortKey) {
        this.toolbar.render();
      }
    });

    api.onSerialData((ev) => {
      const decoded = this.state.appendRawChunks(ev.portKey, ev.chunks);
      const st = this.state.statuses.get(ev.portKey);
      if (st) {
        st.rxBytes = ev.rxBytes;
        st.txBytes = ev.txBytes;
      }
      this.sidebar.pulseActivity();
      if (ev.portKey === this.state.settings.ui.selectedPortKey) {
        this.terminal.enqueueChunks(decoded);
        this.binary.appendChunks(decoded);
        this.toolbar.render();
      }
    });

    api.onSerialChart((ev) => {
      this.state.appendChartPoints(ev.portKey, ev.points);
      if (ev.portKey === this.state.settings.ui.selectedPortKey) {
        this.charts.notifyNewData();
      }
    });
  }

  private async refreshPorts(): Promise<void> {
    try {
      this.state.ports = (await api.listPorts()) ?? [];
      this.sidebar.render();
      this.toolbar.render();
      this.toast('Refreshed serial port list', 'ok');
    } catch (err) {
      this.toast(`Failed to list ports: ${err}`, 'err');
    }
  }

  private async toggleDemoPort(enabled: boolean): Promise<void> {
    try {
      this.state.settings.ui.demoPortEnabled = enabled;
      const ports = (await api.setDemoPortEnabled(enabled)) ?? [];
      this.state.ports = ports;
      if (enabled) {
        const demo = ports.find((p) => p.isVirtual);
        if (demo) {
          await this.selectPort(demo.key, true);
        }
      } else if (this.state.settings.ui.selectedPortKey === 'virtual:demo:telemetry') {
        this.state.settings.ui.selectedPortKey = ports[0]?.key ?? '';
        this.state.scheduleSaveSettings();
      }
      this.renderAll();
    } catch (err) {
      this.toast(`Demo port error: ${err}`, 'err');
    }
  }

  private async selectPort(portKey: string, persist: boolean): Promise<void> {
    const prevKey = this.state.settings.ui.selectedPortKey;
    if (prevKey && prevKey !== portKey) {
      this.state.scheduleSaveProfile(prevKey, true);
    }
    this.state.settings.ui.selectedPortKey = portKey;
    if (persist) {
      this.state.scheduleSaveSettings();
    }

    try {
      const snap = await api.getSessionSnapshot(portKey);
      if (snap?.status) {
        if (snap.status.connected || snap.status.reconnecting || snap.status.error) {
          this.state.statuses.set(portKey, snap.status);
        }
      }
      this.state.replaceBufferFromSnapshot(portKey, snap?.chunks ?? [], snap?.points ?? []);
    } catch {
      // No active session yet — keep local buffer.
    }

    this.renderAll();
  }

  private async toggleConnect(): Promise<void> {
    const port: PortInfo | null = this.state.selectedPort;
    if (!port) return;
    const st = this.state.getStatus(port.key);

    if (st?.connected || st?.reconnecting) {
      try {
        await api.disconnect(port.key);
        this.toast(`Disconnected ${port.name}`, 'ok');
      } catch (err) {
        this.toast(`Disconnect failed: ${err}`, 'err');
      }
      return;
    }

    const cfg = this.state.getProfile(port.key).serial;
    try {
      const next = await api.connect(port.key, port.name, cfg);
      this.state.statuses.set(port.key, next);
      this.toast(`Connected to ${port.name}`, 'ok');
      this.renderAll();
    } catch (err) {
      const errMsg = err instanceof Error ? err.message : String(err);
      this.state.statuses.set(port.key, {
        portKey: port.key,
        portName: port.name,
        connected: false,
        reconnecting: false,
        error: errMsg,
        serialConfig: cfg,
        rxBytes: 0,
        txBytes: 0,
        rxRateBps: 0,
        txRateBps: 0,
        modem: { cts: false, dsr: false, dcd: false, ri: false, dtr: cfg.dtr, rts: cfg.rts },
      });
      this.toolbar.render();
      this.sidebar.render();
    }
  }

  private async applySerialConfig(cfg: SerialConfig): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    this.state.getProfile(port.key).serial = cfg;
    this.state.scheduleSaveProfile(port.key);
    this.toolbar.render();
    if (this.state.getStatus(port.key)?.connected) {
      try {
        await api.updateSerialConfig(port.key, cfg);
        this.toast('Updated port settings live', 'ok');
      } catch (err) {
        this.toast(`Update failed: ${err}`, 'err');
      }
    }
  }

  private async setDTR(state: boolean): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    try {
      await api.setDTR(port.key, state);
      this.state.getProfile(port.key).serial.dtr = state;
      this.state.scheduleSaveProfile(port.key);
    } catch (err) {
      this.toast(`DTR failed: ${err}`, 'err');
    }
  }

  private async setRTS(state: boolean): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    try {
      await api.setRTS(port.key, state);
      this.state.getProfile(port.key).serial.rts = state;
      this.state.scheduleSaveProfile(port.key);
    } catch (err) {
      this.toast(`RTS failed: ${err}`, 'err');
    }
  }

  private async sendBreak(): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    try {
      await api.sendBreak(port.key, 250);
      this.toast('Sent 250 ms Break signal', 'ok');
    } catch (err) {
      this.toast(`Break failed: ${err}`, 'err');
    }
  }

  private async sendText(text: string, lineEnding: string): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    try {
      await api.sendText(port.key, text, lineEnding);
    } catch (err) {
      this.toast(`Send failed: ${err}`, 'err');
    }
  }

  private async sendRaw(data: Uint8Array): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    try {
      await api.sendRawBytes(port.key, data);
    } catch (err) {
      this.toast(`Send failed: ${err}`, 'err');
    }
  }

  private async sendBinary(format: string, payload: string, checksumMode: string): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    try {
      const sent = await api.sendBinary(port.key, format, payload, checksumMode);
      this.toast(`Sent ${sent.length} bytes`, 'ok');
    } catch (err) {
      this.toast(`Binary send failed: ${err}`, 'err');
    }
  }

  private async sendBinaryFile(): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    try {
      const n = await api.sendBinaryFile(port.key);
      if (n > 0) this.toast(`Sent ${n} bytes from file`, 'ok');
    } catch (err) {
      this.toast(`File send failed: ${err}`, 'err');
    }
  }

  private async clearBuffer(): Promise<void> {
    const port = this.state.selectedPort;
    if (!port) return;
    const buf = this.state.getBuffer(port.key);
    buf.chunks = [];
    buf.totalBytes = 0;
    try {
      await api.clearBuffer(port.key);
    } catch {
      // Ignore clear errors when disconnected.
    }
  }

  private async saveTextFile(name: string, content: string): Promise<void> {
    try {
      const path = await api.saveTextFile(name, content);
      if (path) this.toast(`Saved to ${path}`, 'ok');
    } catch (err) {
      this.toast(`Save failed: ${err}`, 'err');
    }
  }

  private async saveBinaryFile(name: string, data: Uint8Array): Promise<void> {
    try {
      const path = await api.saveBinaryFile(name, data);
      if (path) this.toast(`Saved to ${path}`, 'ok');
    } catch (err) {
      this.toast(`Save failed: ${err}`, 'err');
    }
  }

  private async resetAllSettings(): Promise<void> {
    try {
      this.state.settings = await api.resetSettings();
      applyThemeMeta(this.state.settings.ui.theme);
      this.state.ports = (await api.listPorts()) ?? [];
      this.renderAll();
      this.toast('Reset all settings to defaults', 'ok');
    } catch (err) {
      this.toast(`Reset failed: ${err}`, 'err');
    }
  }

  private selectView(view: ViewMode): void {
    this.state.settings.ui.activeView = view;
    this.state.settings.ui.splitView = false;
    this.state.scheduleSaveSettings();
    this.syncViewLayout();
    this.toolbar.render();
    if (view === 'binary') this.binary.rebuildFromState();
    if (view === 'charts') this.charts.requestDraw();
  }

  private toggleSplitView(): void {
    this.state.settings.ui.splitView = !this.state.settings.ui.splitView;
    this.state.scheduleSaveSettings();
    this.syncViewLayout();
    this.toolbar.render();
    if (this.state.settings.ui.splitView) {
      this.charts.requestDraw();
    }
  }

  private syncWorkspaceVisibility(): void {
    const hasPort = !!this.state.selectedPort;
    this.emptyWorkspace.hidden = hasPort;
    this.workspaceBody.hidden = !hasPort;
  }

  private syncViewLayout(): void {
    const ui = this.state.settings.ui;
    const isSplit = ui.splitView;
    this.workspaceBody.classList.toggle('split', isSplit);
    this.splitResizer.hidden = !isSplit;

    if (isSplit) {
      this.terminal.el.hidden = false;
      this.charts.el.hidden = false;
      this.binary.el.hidden = true;
      const ratioPct = Math.round(ui.splitRatio * 100);
      this.terminal.el.style.flex = `0 0 calc(${ratioPct}% - 2px)`;
      this.charts.el.style.flex = `1 1 0%`;
    } else {
      this.terminal.el.style.flex = '';
      this.charts.el.style.flex = '';
      this.terminal.el.hidden = ui.activeView !== 'terminal';
      this.binary.el.hidden = ui.activeView !== 'binary';
      this.charts.el.hidden = ui.activeView !== 'charts';
    }
  }

  private renderAll(): void {
    this.sidebar.render();
    this.toolbar.render();
    this.syncWorkspaceVisibility();
    this.syncViewLayout();
    this.terminal.rebuildFromState();
    this.binary.rebuildFromState();
    this.charts.rebuildFromState();
  }

  private handleGlobalShortcut(e: KeyboardEvent): void {
    if (this.settingsModal.el.open) return;
    if (e.ctrlKey && e.shiftKey && e.key.toLowerCase() === 'c') {
      e.preventDefault();
      void this.toggleConnect();
    } else if (e.ctrlKey && !e.shiftKey && e.key.toLowerCase() === 'f') {
      if (!this.terminal.el.hidden) {
        e.preventDefault();
        this.terminal.toggleSearch(true);
      }
    } else if (e.ctrlKey && !e.shiftKey && e.key.toLowerCase() === 'l') {
      e.preventDefault();
      if (!this.terminal.el.hidden) {
        this.terminal.clearView();
        void this.clearBuffer();
      } else if (!this.charts.el.hidden) {
        const key = this.state.settings.ui.selectedPortKey;
        if (key) {
          this.state.getBuffer(key).points = [];
          void api.clearChartData(key);
          this.charts.requestDraw();
        }
      }
    } else if (e.ctrlKey && !e.shiftKey && e.key === '1') {
      e.preventDefault();
      this.selectView('terminal');
    } else if (e.ctrlKey && !e.shiftKey && e.key === '2') {
      e.preventDefault();
      this.selectView('binary');
    } else if (e.ctrlKey && !e.shiftKey && e.key === '3') {
      e.preventDefault();
      this.selectView('charts');
    }
  }

  private bindVerticalResizer(handle: HTMLElement): void {
    let dragging = false;
    handle.addEventListener('mousedown', (e) => {
      e.preventDefault();
      dragging = true;
      handle.classList.add('dragging');
    });
    window.addEventListener('mousemove', (e) => {
      if (!dragging) return;
      const w = Math.max(220, Math.min(640, Math.round(e.clientX)));
      this.state.settings.ui.sidebarWidth = w;
      this.sidebar.applyWidth(w);
      this.charts.requestDraw();
    });
    window.addEventListener('mouseup', () => {
      if (!dragging) return;
      dragging = false;
      handle.classList.remove('dragging');
      this.state.scheduleSaveSettings();
    });
  }

  private bindHorizontalResizer(handle: HTMLElement): void {
    let dragging = false;
    handle.addEventListener('mousedown', (e) => {
      e.preventDefault();
      dragging = true;
      handle.classList.add('dragging');
    });
    window.addEventListener('mousemove', (e) => {
      if (!dragging) return;
      const rect = this.workspaceBody.getBoundingClientRect();
      if (rect.height <= 0) return;
      const ratio = Math.max(0.2, Math.min(0.8, (e.clientY - rect.top) / rect.height));
      this.state.settings.ui.splitRatio = ratio;
      this.syncViewLayout();
      this.charts.requestDraw();
    });
    window.addEventListener('mouseup', () => {
      if (!dragging) return;
      dragging = false;
      handle.classList.remove('dragging');
      this.state.scheduleSaveSettings();
    });
  }

  private toast(msg: string, kind: 'ok' | 'err' = 'ok'): void {
    const el = document.createElement('div');
    el.className = `toast ${kind}`;
    el.textContent = msg;
    this.toastContainer.append(el);
    window.setTimeout(() => el.remove(), kind === 'err' ? 4500 : 2200);
  }
}

const appRoot = document.getElementById('app');
if (appRoot) {
  const app = new GoTermApp(appRoot);
  void app.init();
}
