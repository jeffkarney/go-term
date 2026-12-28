import type { AppState } from '../state';
import type { FlowControlMode, ParityMode, SerialConfig, StopBitsMode, ViewMode } from '../types';
import { formatBytes, formatRate } from '../utils/format';

const STANDARD_BAUDS = [
  300, 1200, 2400, 4800, 9600, 19200, 38400, 57600,
  115200, 230400, 460800, 921600, 1000000, 2000000,
];

export interface ToolbarCallbacks {
  onToggleConnect: () => void;
  onSerialConfigChange: (cfg: SerialConfig) => void;
  onSetDTR: (state: boolean) => void;
  onSetRTS: (state: boolean) => void;
  onSendBreak: () => void;
  onSelectView: (view: ViewMode) => void;
  onToggleSplit: () => void;
  onDismissError: () => void;
  onRemapVirtualPort: (id: string, targetKey: string, targetName: string, autoOpen: boolean) => Promise<void>;
  onCopyText: (text: string) => void;
}

export class ToolbarComponent {
  readonly el: HTMLElement;
  private readonly portTitleEl: HTMLElement;
  private readonly statusDotEl: HTMLElement;
  private readonly connectBtn: HTMLButtonElement;
  private readonly baudSelect: HTMLSelectElement;
  private readonly customBaudInput: HTMLInputElement;
  private readonly dataBitsSelect: HTMLSelectElement;
  private readonly paritySelect: HTMLSelectElement;
  private readonly stopBitsSelect: HTMLSelectElement;
  private readonly flowSelect: HTMLSelectElement;
  private readonly dtrBtn: HTMLButtonElement;
  private readonly rtsBtn: HTMLButtonElement;
  private readonly breakBtn: HTMLButtonElement;
  private readonly autoRecCheck: HTMLInputElement;
  private readonly ledCTS: HTMLElement;
  private readonly ledDSR: HTMLElement;
  private readonly ledDCD: HTMLElement;
  private readonly ledRI: HTMLElement;
  private readonly rxStatsEl: HTMLElement;
  private readonly txStatsEl: HTMLElement;
  private readonly tabs: HTMLButtonElement[] = [];
  private readonly splitBtn: HTMLButtonElement;
  private readonly vpBar: HTMLElement;
  private readonly errBanner: HTMLElement;
  private readonly errText: HTMLElement;
  private readonly state: AppState;
  private readonly cb: ToolbarCallbacks;

  constructor(state: AppState, cb: ToolbarCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('header');
    this.el.className = 'toolbar';

    // Row 1: Port title, Connect/Disconnect, Framing params
    const row1 = document.createElement('div');
    row1.className = 'toolbar-row';

    const titleWrap = document.createElement('div');
    titleWrap.className = 'selected-port-title';
    this.statusDotEl = document.createElement('span');
    this.statusDotEl.className = 'status-dot';
    this.portTitleEl = document.createElement('span');
    this.portTitleEl.textContent = 'No Port Selected';
    titleWrap.append(this.statusDotEl, this.portTitleEl);

    this.connectBtn = document.createElement('button');
    this.connectBtn.type = 'button';
    this.connectBtn.className = 'btn primary';
    this.connectBtn.title = 'Connect / Disconnect (Ctrl+Shift+C)';
    this.connectBtn.textContent = 'Connect';
    this.connectBtn.addEventListener('click', () => this.cb.onToggleConnect());

    const baudGroup = this.makeGroup('Baud');
    this.baudSelect = document.createElement('select');
    this.baudSelect.className = 'select';
    this.baudSelect.setAttribute('aria-label', 'Baud rate');
    for (const b of STANDARD_BAUDS) {
      const opt = document.createElement('option');
      opt.value = String(b);
      opt.textContent = String(b);
      this.baudSelect.append(opt);
    }
    const customOpt = document.createElement('option');
    customOpt.value = 'custom';
    customOpt.textContent = 'Custom…';
    this.baudSelect.append(customOpt);

    this.customBaudInput = document.createElement('input');
    this.customBaudInput.type = 'number';
    this.customBaudInput.className = 'input mono';
    this.customBaudInput.style.width = '88px';
    this.customBaudInput.min = '50';
    this.customBaudInput.max = '12000000';
    this.customBaudInput.placeholder = 'Baud';
    this.customBaudInput.setAttribute('aria-label', 'Custom baud rate');
    this.customBaudInput.hidden = true;

    this.baudSelect.addEventListener('change', () => {
      const val = this.baudSelect.value;
      const cfg = this.currentSerial();
      if (!cfg) return;
      if (val === 'custom') {
        this.customBaudInput.hidden = false;
        this.customBaudInput.value = String(cfg.customBaudRate > 0 ? cfg.customBaudRate : cfg.baudRate);
        this.customBaudInput.focus();
      } else {
        this.customBaudInput.hidden = true;
        this.cb.onSerialConfigChange({ ...cfg, baudRate: parseInt(val, 10), customBaudRate: 0 });
      }
    });
    this.customBaudInput.addEventListener('change', () => {
      const cfg = this.currentSerial();
      const parsed = parseInt(this.customBaudInput.value, 10);
      if (!cfg || !Number.isFinite(parsed) || parsed < 50) return;
      this.cb.onSerialConfigChange({ ...cfg, customBaudRate: parsed });
    });
    baudGroup.append(this.baudSelect, this.customBaudInput);

    const dataGroup = this.makeGroup('Data');
    this.dataBitsSelect = this.makeSelect(['5', '6', '7', '8'], 'Data bits');
    this.dataBitsSelect.addEventListener('change', () => {
      const cfg = this.currentSerial();
      if (cfg) this.cb.onSerialConfigChange({ ...cfg, dataBits: parseInt(this.dataBitsSelect.value, 10) });
    });
    dataGroup.append(this.dataBitsSelect);

    const parityGroup = this.makeGroup('Parity');
    this.paritySelect = this.makeSelect(
      [['none', 'None'], ['odd', 'Odd'], ['even', 'Even'], ['mark', 'Mark'], ['space', 'Space']],
      'Parity'
    );
    this.paritySelect.addEventListener('change', () => {
      const cfg = this.currentSerial();
      if (cfg) this.cb.onSerialConfigChange({ ...cfg, parity: this.paritySelect.value as ParityMode });
    });
    parityGroup.append(this.paritySelect);

    const stopGroup = this.makeGroup('Stop');
    this.stopBitsSelect = this.makeSelect(['1', '1.5', '2'], 'Stop bits');
    this.stopBitsSelect.addEventListener('change', () => {
      const cfg = this.currentSerial();
      if (cfg) this.cb.onSerialConfigChange({ ...cfg, stopBits: this.stopBitsSelect.value as StopBitsMode });
    });
    stopGroup.append(this.stopBitsSelect);

    const flowGroup = this.makeGroup('Flow');
    this.flowSelect = this.makeSelect(
      [['none', 'None'], ['rtscts', 'RTS/CTS'], ['xonxoff', 'XON/XOFF']],
      'Flow control'
    );
    this.flowSelect.addEventListener('change', () => {
      const cfg = this.currentSerial();
      if (cfg) this.cb.onSerialConfigChange({ ...cfg, flowControl: this.flowSelect.value as FlowControlMode });
    });
    flowGroup.append(this.flowSelect);

    row1.append(titleWrap, this.connectBtn, baudGroup, dataGroup, parityGroup, stopGroup, flowGroup);

    // Row 2: Modem lines, LEDs, Auto-Reconnect, RX/TX counters, View Mode Tabs, Split
    const row2 = document.createElement('div');
    row2.className = 'toolbar-row secondary';

    const leftGroup = document.createElement('div');
    leftGroup.className = 'toolbar-group';
    leftGroup.style.flexWrap = 'wrap';
    leftGroup.style.gap = '6px 10px';

    this.dtrBtn = document.createElement('button');
    this.dtrBtn.type = 'button';
    this.dtrBtn.className = 'btn sm';
    this.dtrBtn.textContent = 'DTR';
    this.dtrBtn.addEventListener('click', () => {
      const cfg = this.currentSerial();
      if (cfg) this.cb.onSetDTR(!cfg.dtr);
    });

    this.rtsBtn = document.createElement('button');
    this.rtsBtn.type = 'button';
    this.rtsBtn.className = 'btn sm';
    this.rtsBtn.textContent = 'RTS';
    this.rtsBtn.addEventListener('click', () => {
      const cfg = this.currentSerial();
      if (cfg) this.cb.onSetRTS(!cfg.rts);
    });

    this.breakBtn = document.createElement('button');
    this.breakBtn.type = 'button';
    this.breakBtn.className = 'btn sm';
    this.breakBtn.textContent = 'Break';
    this.breakBtn.title = 'Send 250 ms serial break signal';
    this.breakBtn.addEventListener('click', () => this.cb.onSendBreak());

    const leds = document.createElement('div');
    leds.className = 'modem-leds';
    this.ledCTS = this.makeLED('CTS');
    this.ledDSR = this.makeLED('DSR');
    this.ledDCD = this.makeLED('DCD');
    this.ledRI = this.makeLED('RI');
    leds.append(this.ledCTS, this.ledDSR, this.ledDCD, this.ledRI);

    const autoLabel = document.createElement('label');
    autoLabel.className = 'check-label';
    this.autoRecCheck = document.createElement('input');
    this.autoRecCheck.type = 'checkbox';
    this.autoRecCheck.addEventListener('change', () => {
      const cfg = this.currentSerial();
      if (cfg) this.cb.onSerialConfigChange({ ...cfg, autoReconnect: this.autoRecCheck.checked });
    });
    autoLabel.append(this.autoRecCheck, document.createTextNode('Auto-reconnect'));

    const stats = document.createElement('div');
    stats.className = 'stats-strip';
    this.rxStatsEl = document.createElement('span');
    this.rxStatsEl.textContent = 'RX: 0 B (0 B/s)';
    this.txStatsEl = document.createElement('span');
    this.txStatsEl.textContent = 'TX: 0 B (0 B/s)';
    stats.append(this.rxStatsEl, this.txStatsEl);

    leftGroup.append(this.dtrBtn, this.rtsBtn, this.breakBtn, leds, autoLabel, stats);

    const rightGroup = document.createElement('div');
    rightGroup.className = 'toolbar-group';

    const tablist = document.createElement('div');
    tablist.className = 'tablist';
    tablist.setAttribute('role', 'tablist');
    tablist.setAttribute('aria-label', 'Workspace mode');

    const tabDefs: Array<{ id: ViewMode; label: string }> = [
      { id: 'terminal', label: 'Terminal' },
      { id: 'binary', label: 'Binary / Hex' },
      { id: 'charts', label: 'Charts' },
      { id: 'firmware', label: 'Firmware' },
    ];
    for (const def of tabDefs) {
      const tab = document.createElement('button');
      tab.type = 'button';
      tab.id = `tab-${def.id}`;
      tab.setAttribute('role', 'tab');
      tab.dataset.view = def.id;
      tab.textContent = def.label;
      tab.setAttribute('aria-selected', 'false');
      tab.addEventListener('click', () => this.cb.onSelectView(def.id));
      tab.addEventListener('keydown', (e) => this.handleTabKey(e, def.id));
      tablist.append(tab);
      this.tabs.push(tab);
    }

    this.splitBtn = document.createElement('button');
    this.splitBtn.type = 'button';
    this.splitBtn.className = 'btn sm';
    this.splitBtn.textContent = 'Split View';
    this.splitBtn.title = 'Show Terminal and Charts side by side (stacked)';
    this.splitBtn.addEventListener('click', () => this.cb.onToggleSplit());

    rightGroup.append(tablist, this.splitBtn);
    row2.append(leftGroup, rightGroup);

    // Virtual port dynamic routing bar
    this.vpBar = document.createElement('div');
    this.vpBar.className = 'toolbar-row secondary vp-routing-bar';
    this.vpBar.hidden = true;

    // Error banner
    this.errBanner = document.createElement('div');
    this.errBanner.className = 'error-banner';
    this.errBanner.hidden = true;
    this.errText = document.createElement('span');
    const dismissBtn = document.createElement('button');
    dismissBtn.type = 'button';
    dismissBtn.className = 'btn sm';
    dismissBtn.textContent = 'Dismiss';
    dismissBtn.addEventListener('click', () => this.cb.onDismissError());
    this.errBanner.append(this.errText, dismissBtn);

    this.el.append(row1, row2, this.vpBar, this.errBanner);
  }

  private currentSerial(): SerialConfig | null {
    const port = this.state.selectedPort;
    if (!port) return null;
    return this.state.getProfile(port.key).serial;
  }

  private makeGroup(label: string): HTMLElement {
    const g = document.createElement('div');
    g.className = 'toolbar-group';
    const lbl = document.createElement('span');
    lbl.className = 'field-label';
    lbl.textContent = label;
    g.append(lbl);
    return g;
  }

  private makeSelect(items: Array<string | [string, string]>, ariaLabel: string): HTMLSelectElement {
    const s = document.createElement('select');
    s.className = 'select';
    s.setAttribute('aria-label', ariaLabel);
    for (const item of items) {
      const opt = document.createElement('option');
      if (Array.isArray(item)) {
        opt.value = item[0];
        opt.textContent = item[1];
      } else {
        opt.value = item;
        opt.textContent = item;
      }
      s.append(opt);
    }
    return s;
  }

  private makeLED(name: string): HTMLElement {
    const el = document.createElement('span');
    el.className = 'modem-led';
    const dot = document.createElement('span');
    dot.className = 'led';
    el.append(dot, document.createTextNode(name));
    return el;
  }

  private handleTabKey(e: KeyboardEvent, current: ViewMode): void {
    const views: ViewMode[] = ['terminal', 'binary', 'charts', 'firmware'];
    const idx = views.indexOf(current);
    let next = -1;
    if (e.key === 'ArrowRight') next = (idx + 1) % views.length;
    else if (e.key === 'ArrowLeft') next = (idx - 1 + views.length) % views.length;
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = views.length - 1;
    if (next >= 0) {
      e.preventDefault();
      this.cb.onSelectView(views[next]);
      this.tabs[next]?.focus();
    }
  }

  private renderVirtualRoutingBar(): void {
    const vp = this.state.selectedVirtualPort;
    if (!vp) {
      this.vpBar.hidden = true;
      return;
    }
    this.vpBar.hidden = false;
    this.vpBar.textContent = '';

    const lbl = document.createElement('span');
    lbl.className = 'field-label';
    lbl.textContent = 'Virtual Route';

    const osChip = document.createElement('span');
    osChip.className = 'chip usb-id';
    osChip.textContent = vp.osPath || 'In-app tap';

    const copyBtn = document.createElement('button');
    copyBtn.type = 'button';
    copyBtn.className = 'btn sm';
    copyBtn.textContent = 'Copy Path';
    copyBtn.addEventListener('click', () => this.cb.onCopyText(vp.symlinkPath || vp.osPath));

    const mapLbl = document.createElement('span');
    mapLbl.className = 'field-label';
    mapLbl.textContent = 'Mapped To →';

    const sel = document.createElement('select');
    sel.className = 'select sm';
    const noneOpt = document.createElement('option');
    noneOpt.value = '';
    noneOpt.textContent = 'Unmapped (standalone)';
    noneOpt.dataset.portName = '';
    sel.append(noneOpt);
    for (const p of this.state.ports) {
      if (p.key === vp.key) continue;
      const opt = document.createElement('option');
      opt.value = p.key;
      opt.dataset.portName = p.name;
      opt.textContent = p.key.startsWith('vport:')
        ? `${p.product || p.name} (virtual)`
        : `${p.name} — ${p.displayName}`;
      sel.append(opt);
    }
    sel.value = vp.targetKey;
    sel.addEventListener('change', () => {
      const opt = sel.selectedOptions[0];
      void this.cb.onRemapVirtualPort(vp.id, sel.value, opt?.dataset.portName ?? '', vp.autoOpenTarget);
    });

    const autoLbl = document.createElement('label');
    autoLbl.className = 'check-label';
    const autoCheck = document.createElement('input');
    autoCheck.type = 'checkbox';
    autoCheck.checked = vp.autoOpenTarget;
    autoCheck.addEventListener('change', () => {
      void this.cb.onRemapVirtualPort(vp.id, vp.targetKey, vp.targetName, autoCheck.checked);
    });
    autoLbl.append(autoCheck, document.createTextNode('Auto-open target'));

    this.vpBar.append(lbl, osChip, copyBtn, mapLbl, sel, autoLbl);

    if (vp.symlinkPath) {
      const sym = document.createElement('span');
      sym.className = 'chip';
      sym.textContent = `link: ${vp.symlinkPath}`;
      this.vpBar.append(sym);
    }
    if (vp.mappedChildren.length > 0) {
      const ch = document.createElement('span');
      ch.className = 'chip';
      ch.textContent = `children: ${vp.mappedChildren.join(', ')}`;
      this.vpBar.append(ch);
    }
  }

  render(): void {
    const port = this.state.selectedPort;
    const ui = this.state.settings.ui;

    for (const tab of this.tabs) {
      const active = !ui.splitView && tab.dataset.view === ui.activeView;
      tab.setAttribute('aria-selected', active ? 'true' : 'false');
      tab.tabIndex = active || (ui.splitView && tab.dataset.view === 'terminal') ? 0 : -1;
    }
    this.splitBtn.classList.toggle('active', ui.splitView);

    this.renderVirtualRoutingBar();

    if (!port) {
      this.portTitleEl.textContent = 'No Port Selected';
      this.statusDotEl.className = 'status-dot';
      this.connectBtn.disabled = true;
      this.connectBtn.textContent = 'Connect';
      this.errBanner.hidden = true;
      return;
    }

    const status = this.state.getStatus(port.key);
    const connected = !!status?.connected;
    const reconnecting = !!status?.reconnecting;
    const cfg = this.state.getProfile(port.key).serial;

    this.portTitleEl.textContent = port.key.startsWith('vport:') ? port.product || port.name : port.name;
    this.statusDotEl.className = 'status-dot';
    if (connected) this.statusDotEl.classList.add('connected');
    else if (reconnecting) this.statusDotEl.classList.add('reconnecting');
    else if (status?.error) this.statusDotEl.classList.add('error');

    this.connectBtn.disabled = false;
    this.connectBtn.classList.toggle('primary', !connected);
    this.connectBtn.classList.toggle('danger', connected);
    this.connectBtn.textContent = connected ? 'Disconnect' : reconnecting ? 'Stop Retry' : 'Connect';

    if (cfg.customBaudRate > 0) {
      this.baudSelect.value = 'custom';
      this.customBaudInput.hidden = false;
      if (document.activeElement !== this.customBaudInput) {
        this.customBaudInput.value = String(cfg.customBaudRate);
      }
    } else if (STANDARD_BAUDS.includes(cfg.baudRate)) {
      this.baudSelect.value = String(cfg.baudRate);
      this.customBaudInput.hidden = true;
    } else {
      this.baudSelect.value = 'custom';
      this.customBaudInput.hidden = false;
      this.customBaudInput.value = String(cfg.baudRate);
    }

    this.dataBitsSelect.value = String(cfg.dataBits);
    this.paritySelect.value = cfg.parity;
    this.stopBitsSelect.value = cfg.stopBits;
    this.flowSelect.value = cfg.flowControl;
    this.autoRecCheck.checked = cfg.autoReconnect;

    this.dtrBtn.classList.toggle('active', connected ? !!status?.modem.dtr : cfg.dtr);
    this.rtsBtn.classList.toggle('active', connected ? !!status?.modem.rts : cfg.rts);
    this.dtrBtn.disabled = !connected;
    this.rtsBtn.disabled = !connected || cfg.flowControl === 'rtscts';
    this.breakBtn.disabled = !connected;

    this.ledCTS.classList.toggle('on', !!status?.modem.cts);
    this.ledDSR.classList.toggle('on', !!status?.modem.dsr);
    this.ledDCD.classList.toggle('on', !!status?.modem.dcd);
    this.ledRI.classList.toggle('on', !!status?.modem.ri);

    this.rxStatsEl.textContent = `RX: ${formatBytes(status?.rxBytes ?? 0)} (${formatRate(status?.rxRateBps ?? 0)})`;
    this.txStatsEl.textContent = `TX: ${formatBytes(status?.txBytes ?? 0)} (${formatRate(status?.txRateBps ?? 0)})`;

    if (status?.error) {
      this.errBanner.hidden = false;
      this.errText.textContent = status.error;
    } else {
      this.errBanner.hidden = true;
    }
  }
}
