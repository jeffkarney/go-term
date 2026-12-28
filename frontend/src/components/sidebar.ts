import type { AppState } from '../state';
import type { PortInfo } from '../types';

export interface SidebarCallbacks {
  onSelectPort: (port: PortInfo) => void;
  onRefresh: () => void;
  onToggleShowSystem: (show: boolean) => void;
  onToggleDemoPort: (enabled: boolean) => void;
  onFilterChange: (filter: string) => void;
  onOpenSettings: () => void;
}

export class SidebarComponent {
  readonly el: HTMLElement;
  private readonly listEl: HTMLElement;
  private readonly countEl: HTMLElement;
  private readonly filterInput: HTMLInputElement;
  private readonly showSystemCheck: HTMLInputElement;
  private readonly demoBtn: HTMLButtonElement;
  private readonly state: AppState;
  private readonly cb: SidebarCallbacks;
  private activityTimer: number | null = null;

  constructor(state: AppState, cb: SidebarCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('aside');
    this.el.className = 'sidebar';
    this.el.setAttribute('aria-label', 'Serial Ports');

    const header = document.createElement('div');
    header.className = 'sidebar-header';

    const titleRow = document.createElement('div');
    titleRow.className = 'sidebar-title-row';

    const brand = document.createElement('span');
    brand.className = 'brand-mark';
    brand.textContent = 'go-term';

    const heading = document.createElement('h1');
    heading.className = 'sidebar-heading';
    heading.textContent = 'Serial Ports';

    this.countEl = document.createElement('span');
    this.countEl.className = 'count-pill';
    this.countEl.textContent = '0';

    const refreshBtn = document.createElement('button');
    refreshBtn.type = 'button';
    refreshBtn.className = 'btn icon-btn sm';
    refreshBtn.title = 'Refresh serial ports';
    refreshBtn.setAttribute('aria-label', 'Refresh serial ports');
    refreshBtn.textContent = '↻';
    refreshBtn.addEventListener('click', () => this.cb.onRefresh());

    titleRow.append(brand, heading, this.countEl, refreshBtn);

    const filterRow = document.createElement('div');
    filterRow.className = 'sidebar-filter-row';

    this.filterInput = document.createElement('input');
    this.filterInput.type = 'search';
    this.filterInput.className = 'input sm';
    this.filterInput.placeholder = 'Filter ports, device, VID:PID…';
    this.filterInput.setAttribute('aria-label', 'Filter serial ports');
    this.filterInput.addEventListener('input', () => this.cb.onFilterChange(this.filterInput.value));

    filterRow.append(this.filterInput);

    const optRow = document.createElement('div');
    optRow.className = 'sidebar-filter-row';
    const sysLabel = document.createElement('label');
    sysLabel.className = 'check-label';
    this.showSystemCheck = document.createElement('input');
    this.showSystemCheck.type = 'checkbox';
    this.showSystemCheck.addEventListener('change', () => this.cb.onToggleShowSystem(this.showSystemCheck.checked));
    sysLabel.append(this.showSystemCheck, document.createTextNode('Show system ports'));
    optRow.append(sysLabel);

    header.append(titleRow, filterRow, optRow);

    this.listEl = document.createElement('div');
    this.listEl.className = 'sidebar-list scroller';
    this.listEl.setAttribute('role', 'listbox');
    this.listEl.setAttribute('aria-label', 'Available serial ports');

    const footer = document.createElement('div');
    footer.className = 'sidebar-footer';

    this.demoBtn = document.createElement('button');
    this.demoBtn.type = 'button';
    this.demoBtn.className = 'btn sm';
    this.demoBtn.title = 'Toggle built-in virtual telemetry port (DEMO://telemetry)';
    this.demoBtn.addEventListener('click', () => {
      this.cb.onToggleDemoPort(!this.state.settings.ui.demoPortEnabled);
    });

    const settingsBtn = document.createElement('button');
    settingsBtn.type = 'button';
    settingsBtn.className = 'btn sm';
    settingsBtn.textContent = 'Settings';
    settingsBtn.addEventListener('click', () => this.cb.onOpenSettings());

    footer.append(this.demoBtn, settingsBtn);

    this.el.append(header, this.listEl, footer);
  }

  applyWidth(width: number): void {
    this.el.style.width = `${width}px`;
  }

  render(): void {
    const ui = this.state.settings.ui;
    this.el.style.width = `${ui.sidebarWidth}px`;
    if (this.filterInput.value !== ui.portFilter) {
      this.filterInput.value = ui.portFilter;
    }
    this.showSystemCheck.checked = ui.showSystemPorts;
    this.demoBtn.classList.toggle('active', ui.demoPortEnabled);
    this.demoBtn.textContent = ui.demoPortEnabled ? 'Demo Port: On' : 'Demo Port';

    const query = ui.portFilter.trim().toLowerCase();
    const visible = this.state.ports.filter((p) => {
      if (!p.isUsb && !p.isVirtual && !ui.showSystemPorts) return false;
      if (!query) return true;
      const hay = [
        p.name,
        p.displayName,
        p.manufacturer,
        p.product,
        p.interface,
        p.vid && p.pid ? `${p.vid}:${p.pid}` : '',
        p.serialNumber,
        p.driver,
        p.usbPath,
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(query);
    });

    this.countEl.textContent = String(visible.length);
    this.listEl.textContent = '';

    if (visible.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'sidebar-empty';
      empty.textContent = this.state.ports.length === 0
        ? 'No serial ports detected. Plug in a USB serial device or enable Demo Port below.'
        : 'No ports match the current filter.';
      this.listEl.append(empty);
      return;
    }

    const usbPorts = visible.filter((p) => p.isUsb);
    const sysPorts = visible.filter((p) => !p.isUsb && !p.isVirtual);
    const virtualPorts = visible.filter((p) => p.isVirtual);

    if (usbPorts.length > 0) {
      this.appendGroup('USB Serial Ports', usbPorts);
    }
    if (sysPorts.length > 0) {
      this.appendGroup('System Serial Ports', sysPorts);
    }
    if (virtualPorts.length > 0) {
      this.appendGroup('Virtual Simulator', virtualPorts);
    }
  }

  pulseActivity(): void {
    if (this.activityTimer !== null) return;
    this.activityTimer = window.setTimeout(() => {
      this.activityTimer = null;
      this.updateActivityDots();
    }, 120);
    this.updateActivityDots();
  }

  private updateActivityDots(): void {
    const now = Date.now();
    const cards = this.listEl.querySelectorAll<HTMLElement>('.port-card[data-key]');
    let anyHot = false;
    for (const card of cards) {
      const key = card.dataset.key ?? '';
      const buf = this.state.buffers.get(key);
      const rxHot = !!buf && now - buf.lastRxAt < 260;
      const txHot = !!buf && now - buf.lastTxAt < 260;
      card.querySelector('.act-dot.rx')?.classList.toggle('hot', rxHot);
      card.querySelector('.act-dot.tx')?.classList.toggle('hot', txHot);
      if (rxHot || txHot) anyHot = true;
    }
    if (anyHot && this.activityTimer === null) {
      this.activityTimer = window.setTimeout(() => {
        this.activityTimer = null;
        this.updateActivityDots();
      }, 280);
    }
  }

  private appendGroup(label: string, ports: PortInfo[]): void {
    const hdr = document.createElement('div');
    hdr.className = 'port-group-header';
    const title = document.createElement('span');
    title.textContent = label;
    const count = document.createElement('span');
    count.textContent = String(ports.length);
    hdr.append(title, count);
    this.listEl.append(hdr);

    for (const port of ports) {
      this.listEl.append(this.buildPortCard(port));
    }
  }

  private buildPortCard(port: PortInfo): HTMLElement {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'port-card';
    btn.setAttribute('role', 'option');
    const selected = this.state.settings.ui.selectedPortKey === port.key;
    btn.setAttribute('aria-selected', selected ? 'true' : 'false');
    btn.dataset.key = port.key;

    const status = this.state.getStatus(port.key);
    const connected = !!status?.connected;
    const reconnecting = !!status?.reconnecting;
    const hasErr = !!status?.error && !connected;

    const tooltipLines = [
      `Port: ${port.name}`,
      port.displayName ? `Device: ${port.displayName}` : '',
      port.manufacturer ? `Manufacturer: ${port.manufacturer}` : '',
      port.vid && port.pid ? `USB ID: ${port.vid}:${port.pid}` : '',
      port.serialNumber ? `Serial: ${port.serialNumber}` : '',
      port.usbPath ? `USB Path: ${port.usbPath}` : '',
      port.driver ? `Driver: ${port.driver}` : '',
      port.byIdPath ? `By-ID: ${port.byIdPath}` : '',
    ].filter(Boolean);
    btn.title = tooltipLines.join('\n');

    const top = document.createElement('div');
    top.className = 'port-card-top';

    const dot = document.createElement('span');
    dot.className = 'status-dot';
    if (connected) dot.classList.add('connected');
    else if (reconnecting) dot.classList.add('reconnecting');
    else if (hasErr) dot.classList.add('error');

    const name = document.createElement('span');
    name.className = 'port-name';
    name.textContent = port.name;

    const act = document.createElement('span');
    act.className = 'activity-dots';
    const rxDot = document.createElement('span');
    rxDot.className = 'act-dot rx';
    rxDot.title = 'RX activity';
    const txDot = document.createElement('span');
    txDot.className = 'act-dot tx';
    txDot.title = 'TX activity';
    act.append(rxDot, txDot);

    top.append(dot, name, act);

    if (connected) {
      const badge = document.createElement('span');
      badge.className = 'port-badge';
      badge.textContent = 'Open';
      top.append(badge);
    } else if (port.isVirtual) {
      const badge = document.createElement('span');
      badge.className = 'port-badge virtual';
      badge.textContent = 'Demo';
      top.append(badge);
    }

    btn.append(top);

    const device = document.createElement('div');
    device.className = 'port-device';
    device.textContent = port.displayName || (port.isUsb ? 'USB Serial Device' : 'System Serial Port');
    btn.append(device);

    if (port.manufacturer) {
      const mfg = document.createElement('div');
      mfg.className = 'port-mfg';
      mfg.textContent = port.manufacturer;
      btn.append(mfg);
    }

    const chips: Array<{ text: string; usb?: boolean }> = [];
    if (port.vid && port.pid) {
      chips.push({ text: `VID:PID ${port.vid}:${port.pid}`, usb: true });
    }
    if (port.serialNumber) {
      const sn = port.serialNumber.length > 18 ? port.serialNumber.slice(0, 16) + '…' : port.serialNumber;
      chips.push({ text: `SN ${sn}` });
    }
    if (port.usbPath) {
      chips.push({ text: `USB ${port.usbPath}` });
    }
    if (port.driver && !port.isVirtual) {
      chips.push({ text: port.driver });
    }

    if (chips.length > 0) {
      const chipRow = document.createElement('div');
      chipRow.className = 'chip-row';
      for (const c of chips) {
        const chip = document.createElement('span');
        chip.className = c.usb ? 'chip usb-id' : 'chip';
        chip.textContent = c.text;
        chipRow.append(chip);
      }
      btn.append(chipRow);
    }

    btn.addEventListener('click', () => this.cb.onSelectPort(port));
    return btn;
  }
}
