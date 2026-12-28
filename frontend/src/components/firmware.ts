import type { AppState } from '../state';
import type {
  BoardPreset,
  FirmwareConfig,
  FirmwareLogEvent,
  FirmwareProgressEvent,
  FirmwareSegment,
  FlashRequest,
} from '../types';

export interface FirmwareCallbacks {
  onConfigChange: (cfg: FirmwareConfig) => void;
  onPickFile: () => Promise<string>;
  onRefreshTools: () => Promise<void>;
  onRefreshDrives: () => Promise<void>;
  onStartFlash: (req: FlashRequest, reconnectAfter: boolean) => Promise<void>;
  onCancelFlash: () => Promise<void>;
  onDetectChip: (req: FlashRequest) => Promise<void>;
  onEraseChip: (req: FlashRequest) => Promise<void>;
}

export class FirmwareComponent {
  readonly el: HTMLElement;
  private readonly boardSelect: HTMLSelectElement;
  private readonly backendSelect: HTMLSelectElement;
  private readonly toolBadge: HTMLElement;
  private readonly notesEl: HTMLElement;
  private readonly fileInput: HTMLInputElement;
  private readonly addrInput: HTMLInputElement;
  private readonly baudInput: HTMLInputElement;
  private readonly eraseCheck: HTMLInputElement;
  private readonly verifyCheck: HTMLInputElement;
  private readonly touchCheck: HTMLInputElement;
  private readonly reconnectCheck: HTMLInputElement;
  private readonly driveRow: HTMLElement;
  private readonly driveSelect: HTMLSelectElement;
  private readonly customRow: HTMLElement;
  private readonly customInput: HTMLInputElement;
  private readonly segmentsWrap: HTMLElement;
  private readonly flashBtn: HTMLButtonElement;
  private readonly cancelBtn: HTMLButtonElement;
  private readonly detectBtn: HTMLButtonElement;
  private readonly eraseBtn: HTMLButtonElement;
  private readonly progressFill: HTMLElement;
  private readonly stageEl: HTMLElement;
  private readonly logEl: HTMLElement;
  private readonly state: AppState;
  private readonly cb: FirmwareCallbacks;

  private running = false;
  private suggestedForPort = '';

  constructor(state: AppState, cb: FirmwareCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('section');
    this.el.className = 'tabpanel';
    this.el.id = 'panel-firmware';
    this.el.setAttribute('role', 'tabpanel');
    this.el.setAttribute('aria-labelledby', 'tab-firmware');
    this.el.hidden = true;

    const scroll = document.createElement('div');
    scroll.className = 'fw-container scroller';

    // Board & Backend Card
    const boardCard = this.makeCard('Target Board & Flasher');
    const row1 = document.createElement('div');
    row1.className = 'fw-row';

    this.boardSelect = document.createElement('select');
    this.boardSelect.className = 'select';
    this.boardSelect.style.minWidth = '250px';
    this.boardSelect.setAttribute('aria-label', 'Target board preset');
    this.boardSelect.addEventListener('change', () => this.onBoardChanged());

    this.backendSelect = document.createElement('select');
    this.backendSelect.className = 'select';
    this.backendSelect.setAttribute('aria-label', 'Flashing backend');
    this.backendSelect.addEventListener('change', () => {
      const cfg = this.cfg();
      cfg.backend = this.backendSelect.value;
      this.cb.onConfigChange(cfg);
      this.syncBackendUI();
    });

    this.toolBadge = document.createElement('span');
    this.toolBadge.className = 'fw-badge';
    this.toolBadge.textContent = 'Checking…';

    const refreshToolsBtn = this.makeBtn('Refresh Tools', () => void this.cb.onRefreshTools());
    row1.append(this.boardSelect, this.backendSelect, this.toolBadge, refreshToolsBtn);

    this.notesEl = document.createElement('div');
    this.notesEl.className = 'fw-notes';
    boardCard.append(row1, this.notesEl);

    // Firmware File Card
    const fileCard = this.makeCard('Firmware Image & Options');
    const fileRow = document.createElement('div');
    fileRow.className = 'fw-row';

    this.fileInput = document.createElement('input');
    this.fileInput.type = 'text';
    this.fileInput.className = 'input mono';
    this.fileInput.style.flex = '1';
    this.fileInput.placeholder = 'Select .bin, .hex, .uf2, .elf, or .dfu file…';
    this.fileInput.addEventListener('change', () => {
      const cfg = this.cfg();
      cfg.filePath = this.fileInput.value.trim();
      this.cb.onConfigChange(cfg);
    });

    const browseBtn = this.makeBtn('Browse…', () => {
      void this.cb.onPickFile().then((path) => {
        if (!path) return;
        this.fileInput.value = path;
        const cfg = this.cfg();
        cfg.filePath = path;
        this.cb.onConfigChange(cfg);
      });
    });

    const addSegBtn = this.makeBtn('+ Segment', () => {
      const cfg = this.cfg();
      cfg.extraSegments = [...(cfg.extraSegments ?? []), { address: '0x1000', filePath: '' }];
      this.cb.onConfigChange(cfg);
      this.renderSegments();
    });
    fileRow.append(this.fileInput, browseBtn, addSegBtn);

    this.segmentsWrap = document.createElement('div');
    this.segmentsWrap.className = 'fw-segments';

    // Drive selector row (for UF2)
    this.driveRow = document.createElement('div');
    this.driveRow.className = 'fw-row';
    const driveLbl = document.createElement('span');
    driveLbl.className = 'field-label';
    driveLbl.textContent = 'UF2 Drive';
    this.driveSelect = document.createElement('select');
    this.driveSelect.className = 'select';
    this.driveSelect.style.minWidth = '240px';
    const scanDrivesBtn = this.makeBtn('Scan Drives', () => void this.cb.onRefreshDrives());
    this.driveRow.append(driveLbl, this.driveSelect, scanDrivesBtn);

    // Custom command row
    this.customRow = document.createElement('div');
    this.customRow.className = 'fw-row';
    const custLbl = document.createElement('span');
    custLbl.className = 'field-label';
    custLbl.textContent = 'Command';
    this.customInput = document.createElement('input');
    this.customInput.type = 'text';
    this.customInput.className = 'input mono';
    this.customInput.style.flex = '1';
    this.customInput.placeholder = 'my-flasher --port {port} --baud {baud} --addr {address} {file}';
    this.customInput.addEventListener('change', () => {
      const cfg = this.cfg();
      cfg.customCommand = this.customInput.value;
      this.cb.onConfigChange(cfg);
    });
    this.customRow.append(custLbl, this.customInput);

    // Params row
    const paramRow = document.createElement('div');
    paramRow.className = 'fw-row';
    const addrLbl = document.createElement('span');
    addrLbl.className = 'field-label';
    addrLbl.textContent = 'Address';
    this.addrInput = document.createElement('input');
    this.addrInput.type = 'text';
    this.addrInput.className = 'input mono';
    this.addrInput.style.width = '112px';
    this.addrInput.addEventListener('change', () => {
      const cfg = this.cfg();
      cfg.address = this.addrInput.value.trim();
      this.cb.onConfigChange(cfg);
    });

    const baudLbl = document.createElement('span');
    baudLbl.className = 'field-label';
    baudLbl.textContent = 'Flash Baud';
    this.baudInput = document.createElement('input');
    this.baudInput.type = 'number';
    this.baudInput.className = 'input mono';
    this.baudInput.style.width = '102px';
    this.baudInput.addEventListener('change', () => {
      const cfg = this.cfg();
      cfg.baudRate = parseInt(this.baudInput.value, 10) || 115200;
      this.cb.onConfigChange(cfg);
    });

    const mkCheck = (label: string, onChange: (v: boolean) => void) => {
      const lbl = document.createElement('label');
      lbl.className = 'check-label';
      const inp = document.createElement('input');
      inp.type = 'checkbox';
      inp.addEventListener('change', () => onChange(inp.checked));
      lbl.append(inp, document.createTextNode(label));
      return { lbl, inp };
    };

    const eraseC = mkCheck('Erase flash', (v) => { const c = this.cfg(); c.eraseFlash = v; this.cb.onConfigChange(c); });
    this.eraseCheck = eraseC.inp;
    const verifyC = mkCheck('Verify', (v) => { const c = this.cfg(); c.verify = v; this.cb.onConfigChange(c); });
    this.verifyCheck = verifyC.inp;
    const touchC = mkCheck('1200-baud touch', (v) => { const c = this.cfg(); c.touch1200 = v; this.cb.onConfigChange(c); });
    this.touchCheck = touchC.inp;
    const recC = mkCheck('Auto-reconnect terminal', (v) => { const c = this.cfg(); c.reconnectAfter = v; this.cb.onConfigChange(c); });
    this.reconnectCheck = recC.inp;

    paramRow.append(addrLbl, this.addrInput, baudLbl, this.baudInput, eraseC.lbl, verifyC.lbl, touchC.lbl, recC.lbl);
    fileCard.append(fileRow, this.segmentsWrap, this.driveRow, this.customRow, paramRow);

    // Actions & Progress Card
    const actCard = this.makeCard('Upload & Output');
    const actRow = document.createElement('div');
    actRow.className = 'fw-row';

    this.flashBtn = document.createElement('button');
    this.flashBtn.type = 'button';
    this.flashBtn.className = 'btn primary';
    this.flashBtn.textContent = 'Flash Firmware';
    this.flashBtn.addEventListener('click', () => {
      const req = this.buildRequest();
      void this.cb.onStartFlash(req, this.cfg().reconnectAfter);
    });

    this.cancelBtn = this.makeBtn('Cancel', () => void this.cb.onCancelFlash());
    this.cancelBtn.disabled = true;

    this.detectBtn = this.makeBtn('Detect Chip', () => void this.cb.onDetectChip(this.buildRequest()));
    this.eraseBtn = this.makeBtn('Erase Chip', () => void this.cb.onEraseChip(this.buildRequest()));
    this.eraseBtn.classList.add('danger');

    const clearLogBtn = this.makeBtn('Clear Log', () => { this.logEl.textContent = ''; });
    actRow.append(this.flashBtn, this.cancelBtn, this.detectBtn, this.eraseBtn, clearLogBtn);

    const progressTrack = document.createElement('div');
    progressTrack.className = 'fw-progress-track';
    this.progressFill = document.createElement('div');
    this.progressFill.className = 'fw-progress-fill';
    progressTrack.append(this.progressFill);

    this.stageEl = document.createElement('div');
    this.stageEl.className = 'fw-stage';
    this.stageEl.textContent = 'Idle';

    this.logEl = document.createElement('div');
    this.logEl.className = 'fw-log scroller';
    this.logEl.setAttribute('aria-label', 'Firmware uploader output');

    actCard.append(actRow, progressTrack, this.stageEl, this.logEl);

    scroll.append(boardCard, fileCard, actCard);
    this.el.append(scroll);
  }

  private cfg(): FirmwareConfig {
    return this.state.settings.firmware;
  }

  private makeCard(title: string): HTMLElement {
    const card = document.createElement('div');
    card.className = 'fw-card';
    const h = document.createElement('h3');
    h.className = 'fw-card-title';
    h.textContent = title;
    card.append(h);
    return card;
  }

  private makeBtn(label: string, onClick: () => void): HTMLButtonElement {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn';
    b.textContent = label;
    b.addEventListener('click', onClick);
    return b;
  }

  private selectedBoard(): BoardPreset | undefined {
    return this.state.boardPresets.find((b) => b.id === this.boardSelect.value);
  }

  private buildRequest(): FlashRequest {
    const cfg = this.cfg();
    const port = this.state.selectedPort;
    return {
      boardId: cfg.boardId,
      backend: cfg.backend,
      portName: port && !port.isVirtual ? port.name : '',
      uf2Drive: this.driveSelect.value,
      filePath: cfg.filePath,
      extraSegments: cfg.extraSegments ?? [],
      baudRate: cfg.baudRate,
      address: cfg.address,
      eraseFlash: cfg.eraseFlash,
      verify: cfg.verify,
      touch1200: cfg.touch1200,
      customCommand: cfg.customCommand,
      toolPaths: cfg.toolPaths ?? {},
    };
  }

  private onBoardChanged(): void {
    const b = this.selectedBoard();
    if (!b) return;
    const cfg = this.cfg();
    cfg.boardId = b.id;
    cfg.backend = b.backends[0] ?? '';
    cfg.address = b.defaultAddress;
    cfg.baudRate = b.defaultBaud;
    this.cb.onConfigChange(cfg);
    this.syncControls();
  }

  syncControls(): void {
    const cfg = this.cfg();
    if (!cfg) return;

    // Populate board presets grouped by family
    const prevSig = Array.from(this.boardSelect.options).map((o) => o.value).join(',');
    const nextSig = this.state.boardPresets.map((b) => b.id).join(',');
    if (prevSig !== nextSig) {
      this.boardSelect.textContent = '';
      const groups = new Map<string, BoardPreset[]>();
      for (const b of this.state.boardPresets) {
        const list = groups.get(b.family) ?? [];
        list.push(b);
        groups.set(b.family, list);
      }
      for (const [family, list] of groups.entries()) {
        const og = document.createElement('optgroup');
        og.label = family;
        for (const b of list) {
          const opt = document.createElement('option');
          opt.value = b.id;
          opt.textContent = b.name;
          og.append(opt);
        }
        this.boardSelect.append(og);
      }
    }

    // Auto-suggest board when selecting a new USB device (once per port key).
    const port = this.state.selectedPort;
    if (port && port.vid && port.key !== this.suggestedForPort) {
      this.suggestedForPort = port.key;
      const vid = port.vid.toUpperCase();
      if (vid === '2E8A') cfg.boardId = 'rp2040';
      else if (vid === '303A') cfg.boardId = 'esp-auto';
      else if (vid === '0483') cfg.boardId = 'stm32-uart';
      else if (vid === '16C0') cfg.boardId = 'teensy41';
      const b = this.state.boardPresets.find((x) => x.id === cfg.boardId);
      if (b && !b.backends.includes(cfg.backend)) {
        cfg.backend = b.backends[0];
        cfg.address = b.defaultAddress;
        cfg.baudRate = b.defaultBaud;
      }
    }

    this.boardSelect.value = cfg.boardId;
    const board = this.selectedBoard();
    this.backendSelect.textContent = '';
    for (const bk of board?.backends ?? ['custom']) {
      const opt = document.createElement('option');
      opt.value = bk;
      opt.textContent = bk;
      this.backendSelect.append(opt);
    }
    if (board && !board.backends.includes(cfg.backend)) {
      cfg.backend = board.backends[0];
    }
    this.backendSelect.value = cfg.backend;
    this.notesEl.textContent = board?.notes ?? '';

    this.fileInput.value = cfg.filePath ?? '';
    this.addrInput.value = cfg.address ?? '0x0';
    this.baudInput.value = String(cfg.baudRate || 115200);
    this.eraseCheck.checked = !!cfg.eraseFlash;
    this.verifyCheck.checked = !!cfg.verify;
    this.touchCheck.checked = !!cfg.touch1200;
    this.reconnectCheck.checked = !!cfg.reconnectAfter;
    this.customInput.value = cfg.customCommand ?? '';

    this.driveSelect.textContent = '';
    if (this.state.uf2Drives.length === 0) {
      const opt = document.createElement('option');
      opt.value = '';
      opt.textContent = 'No UF2 drive detected';
      this.driveSelect.append(opt);
    } else {
      for (const d of this.state.uf2Drives) {
        const opt = document.createElement('option');
        opt.value = d.path;
        opt.textContent = `${d.path}${d.model ? ' — ' + d.model : ''}`;
        this.driveSelect.append(opt);
      }
    }

    this.renderSegments();
    this.syncBackendUI();
  }

  private syncBackendUI(): void {
    const bk = this.backendSelect.value;
    this.driveRow.hidden = bk !== 'builtin-uf2';
    this.customRow.hidden = bk !== 'custom';

    const tool = this.state.flashTools.find((t) => t.id === bk);
    if (bk === 'custom') {
      this.toolBadge.className = 'fw-badge ok';
      this.toolBadge.textContent = 'Custom CLI';
    } else if (tool?.available) {
      this.toolBadge.className = 'fw-badge ok';
      this.toolBadge.textContent = tool.builtin ? 'Built-in Ready' : `Installed (${tool.version || 'OK'})`;
    } else {
      this.toolBadge.className = 'fw-badge missing';
      this.toolBadge.textContent = `${bk} not found (use nix develop .#flashers or install)`;
    }
  }

  private renderSegments(): void {
    this.segmentsWrap.textContent = '';
    const segs = this.cfg().extraSegments ?? [];
    segs.forEach((seg: FirmwareSegment, idx: number) => {
      const row = document.createElement('div');
      row.className = 'fw-row';
      const addr = document.createElement('input');
      addr.type = 'text';
      addr.className = 'input mono sm';
      addr.style.width = '90px';
      addr.placeholder = '0x1000';
      addr.value = seg.address;
      addr.addEventListener('change', () => {
        const c = this.cfg();
        c.extraSegments[idx].address = addr.value.trim();
        this.cb.onConfigChange(c);
      });
      const file = document.createElement('input');
      file.type = 'text';
      file.className = 'input mono sm';
      file.style.flex = '1';
      file.placeholder = 'Segment .bin path';
      file.value = seg.filePath;
      file.addEventListener('change', () => {
        const c = this.cfg();
        c.extraSegments[idx].filePath = file.value.trim();
        this.cb.onConfigChange(c);
      });
      const br = this.makeBtn('…', () => {
        void this.cb.onPickFile().then((p) => {
          if (!p) return;
          file.value = p;
          const c = this.cfg();
          c.extraSegments[idx].filePath = p;
          this.cb.onConfigChange(c);
        });
      });
      br.classList.add('sm');
      const del = this.makeBtn('×', () => {
        const c = this.cfg();
        c.extraSegments = c.extraSegments.filter((_, i) => i !== idx);
        this.cb.onConfigChange(c);
        this.renderSegments();
      });
      del.classList.add('sm');
      row.append(addr, file, br, del);
      this.segmentsWrap.append(row);
    });
  }

  appendLog(ev: FirmwareLogEvent): void {
    const line = document.createElement('div');
    line.className = `fw-log-line ${ev.stream}`;
    line.textContent = ev.line;
    this.logEl.append(line);
    this.logEl.scrollTop = this.logEl.scrollHeight;
  }

  updateProgress(ev: FirmwareProgressEvent): void {
    this.running = ev.running;
    this.progressFill.style.width = `${Math.max(0, Math.min(100, ev.percent))}%`;
    this.progressFill.classList.toggle('err', !!ev.error);
    this.stageEl.textContent = ev.error
      ? `Error: ${ev.error}`
      : `${ev.stage}${ev.percent > 0 && ev.percent < 100 ? ` (${Math.round(ev.percent)}%)` : ''}`;
    this.flashBtn.disabled = this.running;
    this.detectBtn.disabled = this.running;
    this.eraseBtn.disabled = this.running;
    this.cancelBtn.disabled = !this.running;
  }
}
