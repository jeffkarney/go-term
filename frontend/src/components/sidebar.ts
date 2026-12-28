import type { AppState } from '../state';
import type { I2CBusInfo, PortInfo, VirtualPortConfig, VirtualPortInfo } from '../types';

export interface SidebarCallbacks {
  onSelectPort: (port: PortInfo) => void;
  onSelectI2C: (bus: I2CBusInfo) => void;
  onRefresh: () => void;
  onToggleShowSystem: (show: boolean) => void;
  onToggleShowDisplayI2C: (show: boolean) => void;
  onToggleDemoPort: (enabled: boolean) => void;
  onFilterChange: (filter: string) => void;
  onOpenSettings: () => void;
  onCreateVirtualPort: (cfg: VirtualPortConfig) => Promise<void>;
  onDeleteVirtualPort: (id: string) => Promise<void>;
  onRemapVirtualPort: (id: string, targetKey: string, targetName: string, autoOpen: boolean) => Promise<void>;
  onCopyText: (text: string) => void;
}

export class SidebarComponent {
  readonly el: HTMLElement;
  private readonly listEl: HTMLElement;
  private readonly countEl: HTMLElement;
  private readonly filterInput: HTMLInputElement;
  private readonly showSystemCheck: HTMLInputElement;
  private readonly showDisplayI2CCheck: HTMLInputElement;
  private readonly demoBtn: HTMLButtonElement;
  private readonly state: AppState;
  private readonly cb: SidebarCallbacks;
  private activityTimer: number | null = null;
  private showCreator = false;

  constructor(state: AppState, cb: SidebarCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('aside');
    this.el.className = 'sidebar';
    this.el.setAttribute('aria-label', 'Serial Ports and I2C Interfaces');

    const header = document.createElement('div');
    header.className = 'sidebar-header';

    const titleRow = document.createElement('div');
    titleRow.className = 'sidebar-title-row';

    const brand = document.createElement('span');
    brand.className = 'brand-mark';
    brand.textContent = 'go-term';

    const heading = document.createElement('h1');
    heading.className = 'sidebar-heading';
    heading.textContent = 'Devices';

    this.countEl = document.createElement('span');
    this.countEl.className = 'count-pill';
    this.countEl.textContent = '0';

    const refreshBtn = document.createElement('button');
    refreshBtn.type = 'button';
    refreshBtn.className = 'btn icon-btn sm';
    refreshBtn.title = 'Refresh ports and I2C buses';
    refreshBtn.setAttribute('aria-label', 'Refresh devices');
    refreshBtn.textContent = '↻';
    refreshBtn.addEventListener('click', () => this.cb.onRefresh());

    titleRow.append(brand, heading, this.countEl, refreshBtn);

    const filterRow = document.createElement('div');
    filterRow.className = 'sidebar-filter-row';

    this.filterInput = document.createElement('input');
    this.filterInput.type = 'search';
    this.filterInput.className = 'input sm';
    this.filterInput.placeholder = 'Filter ports, device, VID:PID, I2C…';
    this.filterInput.setAttribute('aria-label', 'Filter devices');
    this.filterInput.addEventListener('input', () => this.cb.onFilterChange(this.filterInput.value));
    filterRow.append(this.filterInput);

    const optRow = document.createElement('div');
    optRow.className = 'sidebar-filter-row';
    optRow.style.flexWrap = 'wrap';
    optRow.style.gap = '4px 10px';

    const sysLabel = document.createElement('label');
    sysLabel.className = 'check-label';
    this.showSystemCheck = document.createElement('input');
    this.showSystemCheck.type = 'checkbox';
    this.showSystemCheck.addEventListener('change', () => this.cb.onToggleShowSystem(this.showSystemCheck.checked));
    sysLabel.append(this.showSystemCheck, document.createTextNode('System serial'));

    const i2cLabel = document.createElement('label');
    i2cLabel.className = 'check-label';
    this.showDisplayI2CCheck = document.createElement('input');
    this.showDisplayI2CCheck.type = 'checkbox';
    this.showDisplayI2CCheck.addEventListener('change', () => this.cb.onToggleShowDisplayI2C(this.showDisplayI2CCheck.checked));
    i2cLabel.append(this.showDisplayI2CCheck, document.createTextNode('Display/DDC I2C'));

    optRow.append(sysLabel, i2cLabel);
    header.append(titleRow, filterRow, optRow);

    this.listEl = document.createElement('div');
    this.listEl.className = 'sidebar-list scroller';
    this.listEl.setAttribute('role', 'listbox');
    this.listEl.setAttribute('aria-label', 'Available ports and I2C interfaces');

    const footer = document.createElement('div');
    footer.className = 'sidebar-footer';

    this.demoBtn = document.createElement('button');
    this.demoBtn.type = 'button';
    this.demoBtn.className = 'btn sm';
    this.demoBtn.title = 'Toggle built-in virtual telemetry serial & I2C demo devices';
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
    this.showDisplayI2CCheck.checked = ui.showDisplayI2c;
    this.demoBtn.classList.toggle('active', ui.demoPortEnabled);
    this.demoBtn.textContent = ui.demoPortEnabled ? 'Demo: On' : 'Demo Port';

    const query = ui.portFilter.trim().toLowerCase();
    const matchText = (parts: string[]) => !query || parts.join(' ').toLowerCase().includes(query);

    const visiblePorts = this.state.ports.filter((p) => {
      if (!p.isUsb && !p.isVirtual && !ui.showSystemPorts) return false;
      return matchText([
        p.name, p.displayName, p.manufacturer, p.product, p.interface,
        p.vid && p.pid ? `${p.vid}:${p.pid}` : '', p.serialNumber, p.driver, p.usbPath,
      ]);
    });

    const usbPorts = visiblePorts.filter((p) => p.isUsb);
    const vports = visiblePorts.filter((p) => p.key.startsWith('vport:'));
    const demoPorts = visiblePorts.filter((p) => p.isVirtual && !p.key.startsWith('vport:'));
    const sysPorts = visiblePorts.filter((p) => !p.isUsb && !p.isVirtual);

    const visibleBuses = this.state.i2cBuses.filter((b) => {
      if (b.category === 'display' && !ui.showDisplayI2c) return false;
      return matchText([b.id, b.devPath, b.name, b.category, b.manufacturer, b.product]);
    });

    this.countEl.textContent = String(visiblePorts.length + visibleBuses.length);
    this.listEl.textContent = '';

    // 1. USB Serial Ports
    if (usbPorts.length > 0) {
      this.appendGroup('USB Serial Ports', usbPorts.length);
      for (const port of usbPorts) {
        this.listEl.append(this.buildPortCard(port));
      }
    }

    // 2. Virtual Serial Ports (always show header so user can create one!)
    const vpHdr = document.createElement('div');
    vpHdr.className = 'port-group-header';
    const vpTitle = document.createElement('span');
    vpTitle.textContent = `Virtual Serial Ports (${vports.length + demoPorts.length})`;
    const addBtn = document.createElement('button');
    addBtn.type = 'button';
    addBtn.className = 'btn sm';
    addBtn.textContent = this.showCreator ? 'Cancel' : '+ Virtual';
    addBtn.addEventListener('click', () => {
      this.showCreator = !this.showCreator;
      this.render();
    });
    vpHdr.append(vpTitle, addBtn);
    this.listEl.append(vpHdr);

    if (this.showCreator) {
      this.listEl.append(this.buildVirtualCreator());
    }
    for (const port of vports) {
      const vpInfo = this.state.virtualPorts.find((v) => v.key === port.key);
      this.listEl.append(this.buildPortCard(port, vpInfo));
    }
    for (const port of demoPorts) {
      this.listEl.append(this.buildPortCard(port));
    }

    // 3. System Serial Ports
    if (sysPorts.length > 0) {
      this.appendGroup('System Serial Ports', sysPorts.length);
      for (const port of sysPorts) {
        this.listEl.append(this.buildPortCard(port));
      }
    }

    // 4. I2C Interfaces
    if (visibleBuses.length > 0) {
      this.appendGroup('I2C Interfaces', visibleBuses.length);
      for (const bus of visibleBuses) {
        this.listEl.append(this.buildI2CCard(bus));
      }
    }

    if (usbPorts.length === 0 && vports.length === 0 && demoPorts.length === 0 && sysPorts.length === 0 && visibleBuses.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'sidebar-empty';
      empty.textContent = 'No matching devices. Plug in hardware, create a Virtual Port, or enable Demo Port below.';
      this.listEl.append(empty);
    }
  }

  private buildVirtualCreator(): HTMLElement {
    const form = document.createElement('div');
    form.className = 'vp-creator';

    const nameInput = document.createElement('input');
    nameInput.type = 'text';
    nameInput.className = 'input sm';
    nameInput.placeholder = 'Virtual port name (e.g. GPS Tap)';

    const linkInput = document.createElement('input');
    linkInput.type = 'text';
    linkInput.className = 'input sm mono';
    linkInput.placeholder = 'Optional symlink (/tmp/ttyGPS)';

    const targetSel = this.buildTargetSelect('', '');

    const autoLbl = document.createElement('label');
    autoLbl.className = 'check-label';
    const autoCheck = document.createElement('input');
    autoCheck.type = 'checkbox';
    autoCheck.checked = true;
    autoLbl.append(autoCheck, document.createTextNode('Auto-open target port'));

    const actions = document.createElement('div');
    actions.style.display = 'flex';
    actions.style.gap = '6px';
    const createBtn = document.createElement('button');
    createBtn.type = 'button';
    createBtn.className = 'btn primary sm';
    createBtn.textContent = 'Create';
    createBtn.addEventListener('click', () => {
      const targetKey = targetSel.value;
      const targetOpt = targetSel.selectedOptions[0];
      const targetName = targetOpt?.dataset.portName ?? '';
      void this.cb.onCreateVirtualPort({
        id: '',
        name: nameInput.value.trim() || `Virtual ${this.state.virtualPorts.length + 1}`,
        symlinkPath: linkInput.value.trim(),
        targetKey,
        targetName,
        autoOpenTarget: autoCheck.checked,
      }).then(() => {
        this.showCreator = false;
        this.render();
      });
    });

    actions.append(createBtn);
    form.append(nameInput, linkInput, targetSel, autoLbl, actions);
    return form;
  }

  private buildTargetSelect(excludeKey: string, currentTargetKey: string): HTMLSelectElement {
    const sel = document.createElement('select');
    sel.className = 'select sm';
    sel.style.width = '100%';
    sel.setAttribute('aria-label', 'Mapped target port');

    const noneOpt = document.createElement('option');
    noneOpt.value = '';
    noneOpt.textContent = 'Unmapped (standalone)';
    noneOpt.dataset.portName = '';
    sel.append(noneOpt);

    for (const p of this.state.ports) {
      if (p.key === excludeKey) continue;
      const opt = document.createElement('option');
      opt.value = p.key;
      opt.dataset.portName = p.name;
      opt.textContent = p.key.startsWith('vport:')
        ? `${p.product || p.name} (virtual)`
        : `${p.name} — ${p.displayName}`;
      sel.append(opt);
    }
    sel.value = currentTargetKey;
    return sel;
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

  private appendGroup(label: string, count: number): void {
    const hdr = document.createElement('div');
    hdr.className = 'port-group-header';
    const title = document.createElement('span');
    title.textContent = label;
    const cnt = document.createElement('span');
    cnt.textContent = String(count);
    hdr.append(title, cnt);
    this.listEl.append(hdr);
  }

  private buildPortCard(port: PortInfo, vpInfo?: VirtualPortInfo): HTMLElement {
    const card = document.createElement('div');
    card.className = 'port-card';
    card.setAttribute('role', 'option');
    const selected = this.state.settings.ui.selectedResourceType === 'serial' &&
      this.state.settings.ui.selectedPortKey === port.key;
    card.setAttribute('aria-selected', selected ? 'true' : 'false');
    card.dataset.key = port.key;
    card.tabIndex = 0;

    const status = this.state.getStatus(port.key);
    const connected = !!status?.connected;
    const reconnecting = !!status?.reconnecting;
    const hasErr = !!status?.error && !connected;

    const top = document.createElement('div');
    top.className = 'port-card-top';

    const dot = document.createElement('span');
    dot.className = 'status-dot';
    if (connected || vpInfo?.active) dot.classList.add('connected');
    else if (reconnecting) dot.classList.add('reconnecting');
    else if (hasErr || vpInfo?.error) dot.classList.add('error');

    const name = document.createElement('span');
    name.className = 'port-name';
    name.textContent = vpInfo ? vpInfo.name : port.name;

    const act = document.createElement('span');
    act.className = 'activity-dots';
    const rxDot = document.createElement('span');
    rxDot.className = 'act-dot rx';
    const txDot = document.createElement('span');
    txDot.className = 'act-dot tx';
    act.append(rxDot, txDot);

    top.append(dot, name, act);

    if (connected) {
      const badge = document.createElement('span');
      badge.className = 'port-badge';
      badge.textContent = 'Open';
      top.append(badge);
    }
    if (vpInfo) {
      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'btn sm';
      delBtn.style.padding = '0 5px';
      delBtn.textContent = '×';
      delBtn.title = `Delete virtual port ${vpInfo.name}`;
      delBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        void this.cb.onDeleteVirtualPort(vpInfo.id);
      });
      top.append(delBtn);
    } else if (!connected && port.isVirtual) {
      const badge = document.createElement('span');
      badge.className = 'port-badge virtual';
      badge.textContent = 'Demo';
      top.append(badge);
    }
    card.append(top);

    if (vpInfo) {
      if (vpInfo.osPath) {
        const pathRow = document.createElement('div');
        pathRow.style.display = 'flex';
        pathRow.style.alignItems = 'center';
        pathRow.style.gap = '4px';
        const pSpan = document.createElement('span');
        pSpan.className = 'chip usb-id';
        pSpan.textContent = vpInfo.osPath;
        const copyBtn = document.createElement('button');
        copyBtn.type = 'button';
        copyBtn.className = 'btn sm';
        copyBtn.style.padding = '0 5px';
        copyBtn.textContent = 'Copy';
        copyBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          this.cb.onCopyText(vpInfo.symlinkPath || vpInfo.osPath);
        });
        pathRow.append(pSpan, copyBtn);
        card.append(pathRow);
      }

      const mapSel = this.buildTargetSelect(vpInfo.key, vpInfo.targetKey);
      mapSel.addEventListener('click', (e) => e.stopPropagation());
      mapSel.addEventListener('change', (e) => {
        e.stopPropagation();
        const tOpt = mapSel.selectedOptions[0];
        void this.cb.onRemapVirtualPort(vpInfo.id, mapSel.value, tOpt?.dataset.portName ?? '', vpInfo.autoOpenTarget);
      });
      card.append(mapSel);
    } else {
      const device = document.createElement('div');
      device.className = 'port-device';
      device.textContent = port.displayName || (port.isUsb ? 'USB Serial Device' : 'System Serial Port');
      card.append(device);

      if (port.manufacturer) {
        const mfg = document.createElement('div');
        mfg.className = 'port-mfg';
        mfg.textContent = port.manufacturer;
        card.append(mfg);
      }

      const chips: Array<{ text: string; usb?: boolean }> = [];
      if (port.vid && port.pid) chips.push({ text: `VID:PID ${port.vid}:${port.pid}`, usb: true });
      if (port.serialNumber) {
        const sn = port.serialNumber.length > 18 ? port.serialNumber.slice(0, 16) + '…' : port.serialNumber;
        chips.push({ text: `SN ${sn}` });
      }
      if (port.usbPath) chips.push({ text: `USB ${port.usbPath}` });
      if (port.driver && !port.isVirtual) chips.push({ text: port.driver });
      if (chips.length > 0) {
        const chipRow = document.createElement('div');
        chipRow.className = 'chip-row';
        for (const c of chips) {
          const chip = document.createElement('span');
          chip.className = c.usb ? 'chip usb-id' : 'chip';
          chip.textContent = c.text;
          chipRow.append(chip);
        }
        card.append(chipRow);
      }
    }

    card.addEventListener('click', () => this.cb.onSelectPort(port));
    card.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        this.cb.onSelectPort(port);
      }
    });
    return card;
  }

  private buildI2CCard(bus: I2CBusInfo): HTMLElement {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'port-card';
    btn.setAttribute('role', 'option');
    const selected = this.state.settings.ui.selectedResourceType === 'i2c' &&
      this.state.settings.ui.selectedI2cKey === bus.key;
    btn.setAttribute('aria-selected', selected ? 'true' : 'false');
    btn.title = bus.accessHint || bus.name;

    const top = document.createElement('div');
    top.className = 'port-card-top';
    const dot = document.createElement('span');
    dot.className = bus.accessible ? 'status-dot connected' : 'status-dot';
    const name = document.createElement('span');
    name.className = 'port-name';
    name.textContent = bus.devPath;
    const cat = document.createElement('span');
    cat.className = bus.isVirtual ? 'port-badge virtual' : 'chip';
    cat.textContent = bus.category.toUpperCase();
    top.append(dot, name, cat);

    const desc = document.createElement('div');
    desc.className = 'port-device';
    desc.textContent = bus.name;

    const chips = document.createElement('div');
    chips.className = 'chip-row';
    if (bus.kernelDevices.length > 0) {
      const k = document.createElement('span');
      k.className = 'chip usb-id';
      k.textContent = `${bus.kernelDevices.length} dev${bus.kernelDevices.length === 1 ? '' : 's'}`;
      chips.append(k);
    }
    if (!bus.accessible) {
      const lock = document.createElement('span');
      lock.className = 'chip';
      lock.textContent = 'No access';
      chips.append(lock);
    }
    if (bus.vid && bus.pid) {
      const usb = document.createElement('span');
      usb.className = 'chip usb-id';
      usb.textContent = `VID:PID ${bus.vid}:${bus.pid}`;
      chips.append(usb);
    }

    btn.append(top, desc);
    if (chips.childElementCount > 0) btn.append(chips);
    btn.addEventListener('click', () => this.cb.onSelectI2C(bus));
    return btn;
  }
}
