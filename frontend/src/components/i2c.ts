import { decodeByteArray } from '../api';
import type { AppState } from '../state';
import type {
  BinaryTxFormat,
  I2CBusInfo,
  I2CBusProfile,
  I2CRegisterDumpResult,
  I2CScannedDevice,
  I2CScanResult,
  I2CTransferRequest,
  I2CTransferResult,
} from '../types';
import { bytesToHex, parseBytes } from '../utils/binary';
import { formatTimestamp } from '../utils/format';

export interface I2CCallbacks {
  onProfileChange: (busKey: string, profile: I2CBusProfile) => void;
  onScan: (busId: string, mode: string, startAddr: number, endAddr: number) => Promise<I2CScanResult>;
  onTransfer: (req: I2CTransferRequest) => Promise<I2CTransferResult>;
  onDumpRegisters: (busId: string, addr: number, startReg: number, count: number, force: boolean) => Promise<I2CRegisterDumpResult>;
  onExportText: (defaultName: string, content: string) => void;
  onOpenSetup: (focusModprobeOnly?: boolean) => void;
}

interface TxLogEntry {
  ts: number;
  op: string;
  addr: number;
  writtenHex: string;
  readHex: string;
  readAscii: string;
  uPreview: string;
  durationUs: number;
  error: string;
}

export class I2CComponent {
  readonly el: HTMLElement;
  private readonly busTitle: HTMLElement;
  private readonly busMeta: HTMLElement;
  private readonly hintBanner: HTMLElement;
  private readonly hintText: HTMLElement;
  private readonly modprobeBtn: HTMLButtonElement;
  private readonly permsBtn: HTMLButtonElement;
  private readonly scanModeSelect: HTMLSelectElement;
  private readonly scanStartInput: HTMLInputElement;
  private readonly scanEndInput: HTMLInputElement;
  private readonly scanBtn: HTMLButtonElement;
  private readonly matrixEl: HTMLElement;
  private readonly targetInfoEl: HTMLElement;
  private readonly addrInput: HTMLInputElement;
  private readonly forceCheck: HTMLInputElement;
  private readonly txFormatSelect: HTMLSelectElement;
  private readonly txPayloadInput: HTMLInputElement;
  private readonly readLenInput: HTMLInputElement;
  private readonly pollCheck: HTMLInputElement;
  private readonly pollMsInput: HTMLInputElement;
  private readonly dumpStartInput: HTMLInputElement;
  private readonly dumpLenInput: HTMLInputElement;
  private readonly dumpGrid: HTMLElement;
  private readonly logEl: HTMLElement;
  private readonly state: AppState;
  private readonly cb: I2CCallbacks;

  private lastScan = new Map<string, I2CScanResult>();
  private txLog: TxLogEntry[] = [];
  private pollTimer: number | null = null;

  constructor(state: AppState, cb: I2CCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('section');
    this.el.className = 'i2c-workspace';
    this.el.hidden = true;

    // Top Bus Header Toolbar
    const header = document.createElement('header');
    header.className = 'toolbar';

    const row1 = document.createElement('div');
    row1.className = 'toolbar-row';
    this.busTitle = document.createElement('span');
    this.busTitle.className = 'selected-port-title';
    this.busMeta = document.createElement('span');
    this.busMeta.style.color = 'var(--text-muted)';
    this.busMeta.style.fontSize = '11.5px';

    const spacer = document.createElement('span');
    spacer.className = 'panel-bar-spacer';

    this.scanModeSelect = document.createElement('select');
    this.scanModeSelect.className = 'select sm';
    for (const [val, lbl] of [
      ['auto', 'Scan: Auto (Safe)'],
      ['quick', 'Scan: Quick Write'],
      ['read', 'Scan: Read Byte'],
    ]) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = lbl;
      this.scanModeSelect.append(opt);
    }
    this.scanModeSelect.addEventListener('change', () => this.saveProfile({ scanMode: this.scanModeSelect.value }));

    this.scanStartInput = document.createElement('input');
    this.scanStartInput.type = 'text';
    this.scanStartInput.className = 'input mono sm';
    this.scanStartInput.style.width = '54px';
    this.scanStartInput.title = 'Scan start address (hex)';
    this.scanStartInput.addEventListener('change', () => this.saveProfile({ startAddr: this.parseHexAddr(this.scanStartInput.value, 0x03) }));

    this.scanEndInput = document.createElement('input');
    this.scanEndInput.type = 'text';
    this.scanEndInput.className = 'input mono sm';
    this.scanEndInput.style.width = '54px';
    this.scanEndInput.title = 'Scan end address (hex)';
    this.scanEndInput.addEventListener('change', () => this.saveProfile({ endAddr: this.parseHexAddr(this.scanEndInput.value, 0x77) }));

    this.permsBtn = document.createElement('button');
    this.permsBtn.type = 'button';
    this.permsBtn.className = 'btn sm';
    this.permsBtn.textContent = 'Permissions…';
    this.permsBtn.addEventListener('click', () => this.cb.onOpenSetup(false));

    this.scanBtn = document.createElement('button');
    this.scanBtn.type = 'button';
    this.scanBtn.className = 'btn primary';
    this.scanBtn.textContent = 'Scan Bus';
    this.scanBtn.addEventListener('click', () => void this.runScan());

    row1.append(this.busTitle, this.busMeta, spacer, this.permsBtn, this.scanModeSelect, this.scanStartInput, this.scanEndInput, this.scanBtn);

    this.hintBanner = document.createElement('div');
    this.hintBanner.className = 'error-banner';
    this.hintBanner.hidden = true;
    this.hintText = document.createElement('span');
    this.hintText.className = 'hint-text';
    const hintActions = document.createElement('div');
    hintActions.className = 'hint-actions';
    this.modprobeBtn = document.createElement('button');
    this.modprobeBtn.type = 'button';
    this.modprobeBtn.className = 'btn sm';
    this.modprobeBtn.textContent = 'Load i2c-dev…';
    this.modprobeBtn.hidden = true;
    this.modprobeBtn.addEventListener('click', () => this.cb.onOpenSetup(true));
    const setupAccessBtn = document.createElement('button');
    setupAccessBtn.type = 'button';
    setupAccessBtn.className = 'btn primary sm';
    setupAccessBtn.textContent = 'Setup I2C Access…';
    setupAccessBtn.addEventListener('click', () => this.cb.onOpenSetup(false));
    hintActions.append(this.modprobeBtn, setupAccessBtn);
    this.hintBanner.append(this.hintText, hintActions);
    header.append(row1, this.hintBanner);

    // Body scrollable
    const body = document.createElement('div');
    body.className = 'i2c-body scroller';

    // Address Matrix card
    const matrixCard = this.makeCard('7-Bit Address Map (0x00–0x7F) — Click any address to target');
    this.matrixEl = document.createElement('div');
    this.matrixEl.className = 'i2c-matrix';
    matrixCard.append(this.matrixEl);

    // Talk to Device card
    const talkCard = this.makeCard('Talk to Device');
    this.targetInfoEl = document.createElement('div');
    this.targetInfoEl.className = 'fw-notes';

    const talkRow = document.createElement('div');
    talkRow.className = 'fw-row';

    const addrLbl = document.createElement('span');
    addrLbl.className = 'field-label';
    addrLbl.textContent = 'Addr';
    this.addrInput = document.createElement('input');
    this.addrInput.type = 'text';
    this.addrInput.className = 'input mono';
    this.addrInput.style.width = '68px';
    this.addrInput.addEventListener('change', () => {
      const a = this.parseHexAddr(this.addrInput.value, 0x76);
      this.addrInput.value = `0x${a.toString(16).toUpperCase().padStart(2, '0')}`;
      this.saveProfile({ targetAddr: a });
      this.renderMatrix();
      this.renderTargetInfo();
    });

    const forceLbl = document.createElement('label');
    forceLbl.className = 'check-label';
    this.forceCheck = document.createElement('input');
    this.forceCheck.type = 'checkbox';
    this.forceCheck.addEventListener('change', () => this.saveProfile({ forceSlave: this.forceCheck.checked }));
    forceLbl.append(this.forceCheck, document.createTextNode('Force'));

    this.txFormatSelect = document.createElement('select');
    this.txFormatSelect.className = 'select sm';
    for (const [val, lbl] of [['hex', 'Hex'], ['dec', 'Dec'], ['bin', 'Bin'], ['escape', 'ASCII']]) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = lbl;
      this.txFormatSelect.append(opt);
    }
    this.txFormatSelect.addEventListener('change', () => this.saveProfile({ txFormat: this.txFormatSelect.value as BinaryTxFormat }));

    this.txPayloadInput = document.createElement('input');
    this.txPayloadInput.type = 'text';
    this.txPayloadInput.className = 'input mono';
    this.txPayloadInput.style.flex = '1';
    this.txPayloadInput.style.minWidth = '130px';
    this.txPayloadInput.placeholder = 'Register / bytes (e.g. D0 or 20 DE AD)';
    this.txPayloadInput.addEventListener('change', () => this.saveProfile({ txPayload: this.txPayloadInput.value }));

    const rdLbl = document.createElement('span');
    rdLbl.className = 'field-label';
    rdLbl.textContent = 'Read len';
    this.readLenInput = document.createElement('input');
    this.readLenInput.type = 'number';
    this.readLenInput.className = 'input mono';
    this.readLenInput.style.width = '66px';
    this.readLenInput.min = '0';
    this.readLenInput.max = '4096';
    this.readLenInput.addEventListener('change', () => this.saveProfile({ readLen: parseInt(this.readLenInput.value, 10) || 1 }));

    talkRow.append(addrLbl, this.addrInput, forceLbl, this.txFormatSelect, this.txPayloadInput, rdLbl, this.readLenInput);

    const actionRow = document.createElement('div');
    actionRow.className = 'fw-row';
    const writeBtn = this.makeBtn('Write', () => void this.runTransfer('write'));
    const readBtn = this.makeBtn('Read', () => void this.runTransfer('read'));
    const wrBtn = this.makeBtn('Write → Read', () => void this.runTransfer('write_read'));
    wrBtn.classList.add('primary');

    const pollLbl = document.createElement('label');
    pollLbl.className = 'check-label';
    this.pollCheck = document.createElement('input');
    this.pollCheck.type = 'checkbox';
    this.pollCheck.addEventListener('change', () => this.syncPollTimer());
    pollLbl.append(this.pollCheck, document.createTextNode('Poll W→R'));

    this.pollMsInput = document.createElement('input');
    this.pollMsInput.type = 'number';
    this.pollMsInput.className = 'input mono sm';
    this.pollMsInput.style.width = '66px';
    this.pollMsInput.min = '100';
    this.pollMsInput.addEventListener('change', () => {
      this.saveProfile({ pollIntervalMs: Math.max(100, parseInt(this.pollMsInput.value, 10) || 1000) });
      this.syncPollTimer();
    });

    const dSpacer = document.createElement('span');
    dSpacer.className = 'panel-bar-spacer';

    const dStartLbl = document.createElement('span');
    dStartLbl.className = 'field-label';
    dStartLbl.textContent = 'Reg';
    this.dumpStartInput = document.createElement('input');
    this.dumpStartInput.type = 'text';
    this.dumpStartInput.className = 'input mono sm';
    this.dumpStartInput.style.width = '54px';
    this.dumpStartInput.addEventListener('change', () => this.saveProfile({ dumpStart: this.parseHexAddr(this.dumpStartInput.value, 0) }));

    const dLenLbl = document.createElement('span');
    dLenLbl.className = 'field-label';
    dLenLbl.textContent = 'Count';
    this.dumpLenInput = document.createElement('input');
    this.dumpLenInput.type = 'number';
    this.dumpLenInput.className = 'input mono sm';
    this.dumpLenInput.style.width = '60px';
    this.dumpLenInput.min = '1';
    this.dumpLenInput.max = '256';
    this.dumpLenInput.addEventListener('change', () => this.saveProfile({ dumpLen: Math.max(1, Math.min(256, parseInt(this.dumpLenInput.value, 10) || 256)) }));

    const dumpBtn = this.makeBtn('Dump Registers', () => void this.runDump());

    actionRow.append(writeBtn, readBtn, wrBtn, pollLbl, this.pollMsInput, dSpacer, dStartLbl, this.dumpStartInput, dLenLbl, this.dumpLenInput, dumpBtn);

    this.dumpGrid = document.createElement('div');
    this.dumpGrid.className = 'i2c-dump scroller';
    this.dumpGrid.hidden = true;

    talkCard.append(this.targetInfoEl, talkRow, actionRow, this.dumpGrid);

    // Transaction Log card
    const logCard = this.makeCard('Transaction Log');
    const logBar = document.createElement('div');
    logBar.className = 'fw-row';
    const exportLogBtn = this.makeBtn('Export Log', () => {
      const txt = this.txLog.map((e) =>
        `${formatTimestamp(e.ts)} ${e.op.toUpperCase()} 0x${e.addr.toString(16).toUpperCase().padStart(2, '0')} W=[${e.writtenHex}] R=[${e.readHex}] ${e.error ? 'ERR:' + e.error : e.durationUs + 'us'}`
      ).join('\n') + '\n';
      this.cb.onExportText('go-term-i2c.log', txt);
    });
    const clearLogBtn = this.makeBtn('Clear', () => {
      this.txLog = [];
      this.renderLog();
    });
    logBar.append(exportLogBtn, clearLogBtn);

    this.logEl = document.createElement('div');
    this.logEl.className = 'fw-log scroller';
    logCard.append(logBar, this.logEl);

    body.append(matrixCard, talkCard, logCard);
    this.el.append(header, body);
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
    b.className = 'btn sm';
    b.textContent = label;
    b.addEventListener('click', onClick);
    return b;
  }

  private bus(): I2CBusInfo | null {
    return this.state.selectedI2CBus;
  }

  private saveProfile(patch: Partial<I2CBusProfile>): void {
    const b = this.bus();
    if (!b) return;
    const next = { ...this.state.getI2CProfile(b.key), ...patch };
    this.cb.onProfileChange(b.key, next);
  }

  private parseHexAddr(s: string, fallback: number): number {
    const cleaned = s.trim().replace(/^0[xX]/, '');
    const v = parseInt(cleaned, 16);
    if (!Number.isFinite(v) || v < 0 || v > 0x7f) return fallback;
    return v;
  }

  render(): void {
    const b = this.bus();
    if (!b) return;
    const prof = this.state.getI2CProfile(b.key);

    this.busTitle.textContent = b.devPath;
    this.busMeta.textContent = `${b.name} (${b.category})${b.capabilities.length ? ' · ' + b.capabilities.join(', ') : ''}`;
    this.permsBtn.hidden = b.isVirtual;
    if (!b.accessible && b.accessHint) {
      this.hintBanner.hidden = false;
      this.hintText.textContent = b.accessHint;
      const lowerHint = b.accessHint.toLowerCase();
      this.modprobeBtn.hidden = !(lowerHint.includes('not found') || lowerHint.includes('modprobe'));
    } else {
      this.hintBanner.hidden = true;
    }
    this.scanBtn.disabled = !b.accessible;

    this.scanModeSelect.value = prof.scanMode;
    this.scanStartInput.value = `0x${prof.startAddr.toString(16).toUpperCase().padStart(2, '0')}`;
    this.scanEndInput.value = `0x${prof.endAddr.toString(16).toUpperCase().padStart(2, '0')}`;
    this.addrInput.value = `0x${prof.targetAddr.toString(16).toUpperCase().padStart(2, '0')}`;
    this.forceCheck.checked = prof.forceSlave;
    this.txFormatSelect.value = prof.txFormat;
    this.txPayloadInput.value = prof.txPayload;
    this.readLenInput.value = String(prof.readLen);
    this.pollMsInput.value = String(prof.pollIntervalMs || 1000);
    this.dumpStartInput.value = `0x${prof.dumpStart.toString(16).toUpperCase().padStart(2, '0')}`;
    this.dumpLenInput.value = String(prof.dumpLen || 256);

    this.renderMatrix();
    this.renderTargetInfo();
    this.renderLog();
  }

  private renderMatrix(): void {
    const b = this.bus();
    if (!b) return;
    const prof = this.state.getI2CProfile(b.key);
    const scan = this.lastScan.get(b.id);
    const devMap = new Map<number, I2CScannedDevice>();
    if (scan) {
      for (const d of scan.devices) devMap.set(d.addr, d);
    }
    const kernMap = new Map<number, string>();
    for (const k of b.kernelDevices) kernMap.set(k.addr, k.name || k.driver);

    this.matrixEl.textContent = '';

    // Column header row
    const corner = document.createElement('div');
    corner.className = 'i2c-cell hdr';
    this.matrixEl.append(corner);
    for (let c = 0; c < 16; c++) {
      const th = document.createElement('div');
      th.className = 'i2c-cell hdr';
      th.textContent = c.toString(16).toUpperCase();
      this.matrixEl.append(th);
    }

    for (let r = 0; r < 8; r++) {
      const rh = document.createElement('div');
      rh.className = 'i2c-cell hdr';
      rh.textContent = `${r.toString(16).toUpperCase()}0`;
      this.matrixEl.append(rh);

      for (let c = 0; c < 16; c++) {
        const addr = r * 16 + c;
        const hex = addr.toString(16).toUpperCase().padStart(2, '0');
        const cell = document.createElement('button');
        cell.type = 'button';
        cell.className = 'i2c-cell';
        const scanned = devMap.get(addr);
        const kern = kernMap.get(addr);

        if (addr < 0x03 || addr > 0x77) {
          cell.classList.add('reserved');
          cell.textContent = '--';
          cell.disabled = true;
        } else if (scanned?.status === 'found') {
          cell.classList.add('found');
          cell.textContent = hex;
        } else if (scanned?.status === 'kernel_busy' || kern) {
          cell.classList.add('busy');
          cell.textContent = 'UU';
        } else {
          cell.textContent = hex;
        }

        if (prof.targetAddr === addr) cell.classList.add('selected');

        const tipParts = [`0x${hex}`];
        if (kern) tipParts.push(`Kernel: ${kern}`);
        if (scanned?.candidates?.length) tipParts.push(`Possible: ${scanned.candidates.join(', ')}`);
        cell.title = tipParts.join(' · ');

        cell.addEventListener('click', () => {
          this.addrInput.value = `0x${hex}`;
          this.saveProfile({ targetAddr: addr });
          this.renderMatrix();
          this.renderTargetInfo();
        });
        this.matrixEl.append(cell);
      }
    }
  }

  private renderTargetInfo(): void {
    const b = this.bus();
    if (!b) return;
    const addr = this.state.getI2CProfile(b.key).targetAddr;
    const scan = this.lastScan.get(b.id);
    const dev = scan?.devices.find((d) => d.addr === addr);
    const kern = b.kernelDevices.find((k) => k.addr === addr);
    const parts = [`Target: 0x${addr.toString(16).toUpperCase().padStart(2, '0')}`];
    if (kern) parts.push(`Kernel device: ${kern.name} (${kern.driver})`);
    if (dev?.candidates?.length) parts.push(`Known chips: ${dev.candidates.join(', ')}`);
    this.targetInfoEl.textContent = parts.join(' · ');
  }

  private async runScan(): Promise<void> {
    const b = this.bus();
    if (!b) return;
    const prof = this.state.getI2CProfile(b.key);
    this.scanBtn.disabled = true;
    this.scanBtn.textContent = 'Scanning…';
    try {
      const res = await this.cb.onScan(b.id, prof.scanMode, prof.startAddr, prof.endAddr);
      this.lastScan.set(b.id, res);
      this.renderMatrix();
      this.renderTargetInfo();
      this.txLog.unshift({
        ts: Date.now(),
        op: 'scan',
        addr: 0,
        writtenHex: `${prof.scanMode}`,
        readHex: `${res.foundCount} found, ${res.busyCount} busy`,
        readAscii: '',
        uPreview: '',
        durationUs: res.durationMs * 1000,
        error: '',
      });
      this.renderLog();
    } catch (err) {
      this.txLog.unshift({
        ts: Date.now(),
        op: 'scan',
        addr: 0,
        writtenHex: '',
        readHex: '',
        readAscii: '',
        uPreview: '',
        durationUs: 0,
        error: String(err),
      });
      this.renderLog();
    } finally {
      this.scanBtn.disabled = !b.accessible;
      this.scanBtn.textContent = 'Scan Bus';
    }
  }

  private async runTransfer(op: 'write' | 'read' | 'write_read'): Promise<void> {
    const b = this.bus();
    if (!b) return;
    const prof = this.state.getI2CProfile(b.key);
    const fmt = this.txFormatSelect.value as BinaryTxFormat;
    let writeHex = '';
    if (op === 'write' || op === 'write_read') {
      const parsed = parseBytes(fmt, this.txPayloadInput.value);
      if (parsed.error) {
        this.txLog.unshift({
          ts: Date.now(),
          op,
          addr: prof.targetAddr,
          writtenHex: '',
          readHex: '',
          readAscii: '',
          uPreview: '',
          durationUs: 0,
          error: parsed.error,
        });
        this.renderLog();
        return;
      }
      writeHex = bytesToHex(parsed.bytes);
    }

    try {
      const res = await this.cb.onTransfer({
        busId: b.id,
        addr: prof.targetAddr,
        op,
        writeHex,
        readLen: parseInt(this.readLenInput.value, 10) || 0,
        force: this.forceCheck.checked,
      });
      const bytes = decodeByteArray(res.readData);
      let uPreview = '';
      if (bytes.length >= 1) {
        uPreview = `u8=${bytes[0]}`;
        if (bytes.length >= 2) {
          uPreview += ` u16LE=${bytes[0] | (bytes[1] << 8)} u16BE=${(bytes[0] << 8) | bytes[1]}`;
        }
      }
      this.txLog.unshift({
        ts: Date.now(),
        op,
        addr: prof.targetAddr,
        writtenHex: writeHex,
        readHex: res.readHex,
        readAscii: res.readAscii,
        uPreview,
        durationUs: res.durationUs,
        error: res.error || '',
      });
    } catch (err) {
      this.txLog.unshift({
        ts: Date.now(),
        op,
        addr: prof.targetAddr,
        writtenHex: writeHex,
        readHex: '',
        readAscii: '',
        uPreview: '',
        durationUs: 0,
        error: String(err),
      });
    }
    if (this.txLog.length > 200) this.txLog.length = 200;
    this.renderLog();
  }

  private async runDump(): Promise<void> {
    const b = this.bus();
    if (!b) return;
    const prof = this.state.getI2CProfile(b.key);
    try {
      const dump = await this.cb.onDumpRegisters(b.id, prof.targetAddr, prof.dumpStart, prof.dumpLen, this.forceCheck.checked);
      const data = decodeByteArray(dump.data);
      this.dumpGrid.hidden = false;
      this.dumpGrid.textContent = '';
      for (let off = 0; off < data.length; off += 16) {
        const slice = data.subarray(off, off + 16);
        const row = document.createElement('div');
        row.className = 'hex-row';
        const oEl = document.createElement('span');
        oEl.className = 'hex-offset';
        oEl.textContent = `0x${(dump.startReg + off).toString(16).toUpperCase().padStart(2, '0')}`;
        const hEl = document.createElement('span');
        hEl.textContent = bytesToHex(slice);
        hEl.style.flex = '1';
        const aEl = document.createElement('span');
        aEl.className = 'hex-ascii';
        aEl.textContent = Array.from(slice).map((v) => (v >= 0x20 && v <= 0x7e ? String.fromCharCode(v) : '.')).join('');
        row.append(oEl, hEl, aEl);
        this.dumpGrid.append(row);
      }
    } catch (err) {
      this.dumpGrid.hidden = false;
      this.dumpGrid.textContent = `Register dump failed: ${err}`;
    }
  }

  private renderLog(): void {
    this.logEl.textContent = '';
    if (this.txLog.length === 0) {
      const empty = document.createElement('div');
      empty.style.color = 'var(--text-muted)';
      empty.textContent = 'No I2C transactions yet.';
      this.logEl.append(empty);
      return;
    }
    for (const e of this.txLog) {
      const row = document.createElement('div');
      row.className = e.error ? 'fw-log-line error' : 'fw-log-line info';
      const addrStr = e.op === 'scan' ? '' : ` 0x${e.addr.toString(16).toUpperCase().padStart(2, '0')}`;
      const wStr = e.writtenHex ? ` W=[${e.writtenHex}]` : '';
      const rStr = e.readHex ? ` R=[${e.readHex}]${e.readAscii ? ` "${e.readAscii}"` : ''}${e.uPreview ? ` (${e.uPreview})` : ''}` : '';
      row.textContent = `[${formatTimestamp(e.ts)}] ${e.op.toUpperCase()}${addrStr}${wStr}${rStr} ${e.error ? 'ERR: ' + e.error : `(${e.durationUs} µs)`}`;
      this.logEl.append(row);
    }
  }

  private syncPollTimer(): void {
    if (this.pollTimer !== null) {
      window.clearInterval(this.pollTimer);
      this.pollTimer = null;
    }
    if (!this.pollCheck.checked || this.el.hidden) return;
    const ms = Math.max(100, parseInt(this.pollMsInput.value, 10) || 1000);
    this.pollTimer = window.setInterval(() => {
      if (this.el.hidden || !this.pollCheck.checked) return;
      void this.runTransfer('write_read');
    }, ms);
  }
}
