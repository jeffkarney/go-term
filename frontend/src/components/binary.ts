import type { AppState, DecodedChunk } from '../state';
import type { BinaryConfig, BinaryTxFormat, ChecksumMode, FrameMode, PacketPreset } from '../types';
import { appendChecksum, bytesToHex, inspectBytes, parseBytes } from '../utils/binary';
import { formatTimestamp } from '../utils/format';

export interface BinaryCallbacks {
  onConfigChange: (cfg: BinaryConfig) => void;
  onSendBinary: (format: BinaryTxFormat, payload: string, checksum: ChecksumMode) => void;
  onSendFile: () => void;
  onExportRaw: (data: Uint8Array) => void;
  onClear: () => void;
}

interface HexFrame {
  direction: 'rx' | 'tx';
  timestampMs: number;
  offset: number;
  bytes: Uint8Array;
}

export class BinaryComponent {
  readonly el: HTMLElement;
  private readonly viewport: HTMLElement;
  private readonly bytesPerRowSelect: HTMLSelectElement;
  private readonly frameModeSelect: HTMLSelectElement;
  private readonly timeoutInput: HTMLInputElement;
  private readonly delimInput: HTMLInputElement;
  private readonly inspectorEl: HTMLElement;
  private readonly txFormatSelect: HTMLSelectElement;
  private readonly txPayloadInput: HTMLInputElement;
  private readonly checksumSelect: HTMLSelectElement;
  private readonly presetNameInput: HTMLInputElement;
  private readonly previewEl: HTMLElement;
  private readonly presetBar: HTMLElement;
  private readonly state: AppState;
  private readonly cb: BinaryCallbacks;

  private frames: HexFrame[] = [];
  private flatBytes: number[] = [];
  private selStart = -1;
  private selEnd = -1;
  private dragging = false;
  private appendTimer: number | null = null;

  constructor(state: AppState, cb: BinaryCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('section');
    this.el.className = 'tabpanel';
    this.el.id = 'panel-binary';
    this.el.setAttribute('role', 'tabpanel');
    this.el.setAttribute('aria-labelledby', 'tab-binary');
    this.el.hidden = true;

    // Top bar
    const bar = document.createElement('div');
    bar.className = 'panel-bar';

    const rowLbl = document.createElement('span');
    rowLbl.className = 'field-label';
    rowLbl.textContent = 'Cols';
    this.bytesPerRowSelect = document.createElement('select');
    this.bytesPerRowSelect.className = 'select sm';
    for (const n of [8, 16, 32]) {
      const opt = document.createElement('option');
      opt.value = String(n);
      opt.textContent = `${n} B/row`;
      this.bytesPerRowSelect.append(opt);
    }
    this.bytesPerRowSelect.addEventListener('change', () => {
      this.updateCfg({ bytesPerRow: parseInt(this.bytesPerRowSelect.value, 10) });
      this.rebuildFromState();
    });

    const frameLbl = document.createElement('span');
    frameLbl.className = 'field-label';
    frameLbl.textContent = 'Framing';
    this.frameModeSelect = document.createElement('select');
    this.frameModeSelect.className = 'select sm';
    for (const [val, lbl] of [
      ['stream', 'Continuous Stream'],
      ['timeout', 'Gap Timeout'],
      ['delimiter', 'Delimiter (Hex)'],
    ]) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = lbl;
      this.frameModeSelect.append(opt);
    }
    this.frameModeSelect.addEventListener('change', () => {
      this.updateCfg({ frameMode: this.frameModeSelect.value as FrameMode });
      this.syncFrameInputs();
      this.rebuildFromState();
    });

    this.timeoutInput = document.createElement('input');
    this.timeoutInput.type = 'number';
    this.timeoutInput.className = 'input sm mono';
    this.timeoutInput.style.width = '64px';
    this.timeoutInput.min = '5';
    this.timeoutInput.max = '5000';
    this.timeoutInput.title = 'Inter-byte gap timeout in milliseconds';
    this.timeoutInput.addEventListener('change', () => {
      const ms = Math.max(5, Math.min(5000, parseInt(this.timeoutInput.value, 10) || 25));
      this.timeoutInput.value = String(ms);
      this.updateCfg({ frameTimeoutMs: ms });
      this.rebuildFromState();
    });

    this.delimInput = document.createElement('input');
    this.delimInput.type = 'text';
    this.delimInput.className = 'input sm mono';
    this.delimInput.style.width = '78px';
    this.delimInput.placeholder = '0A';
    this.delimInput.title = 'Frame delimiter bytes in hex (e.g. 0D 0A or AA 55)';
    this.delimInput.addEventListener('change', () => {
      this.updateCfg({ frameDelimiterHex: this.delimInput.value.trim() || '0A' });
      this.rebuildFromState();
    });

    const spacer = document.createElement('span');
    spacer.className = 'panel-bar-spacer';

    const sendFileBtn = this.makeBtn('Send File', () => this.cb.onSendFile());
    const exportBtn = this.makeBtn('Export .bin', () => this.cb.onExportRaw(new Uint8Array(this.flatBytes)));
    const clearBtn = this.makeBtn('Clear', () => {
      if (this.appendTimer !== null) {
        window.clearTimeout(this.appendTimer);
        this.appendTimer = null;
      }
      this.frames = [];
      this.flatBytes = [];
      this.selStart = -1;
      this.selEnd = -1;
      this.renderRows();
      this.renderInspector();
      this.cb.onClear();
    });

    bar.append(
      rowLbl,
      this.bytesPerRowSelect,
      frameLbl,
      this.frameModeSelect,
      this.timeoutInput,
      this.delimInput,
      spacer,
      sendFileBtn,
      exportBtn,
      clearBtn
    );

    // Hex viewport
    this.viewport = document.createElement('div');
    this.viewport.className = 'binary-viewport scroller';
    this.viewport.tabIndex = 0;
    this.viewport.setAttribute('aria-label', 'Binary hex viewer');
    window.addEventListener('mouseup', () => {
      this.dragging = false;
    });

    // Byte Inspector strip
    this.inspectorEl = document.createElement('div');
    this.inspectorEl.className = 'inspector-strip';
    this.inspectorEl.textContent = 'Click or drag across bytes above to inspect values (u8/i8/u16/u32/f32/f64 LE & BE, CRC).';

    // TX Builder
    const txPanel = document.createElement('div');
    txPanel.className = 'binary-tx-panel';

    const txRow = document.createElement('div');
    txRow.className = 'binary-tx-row';

    this.txFormatSelect = document.createElement('select');
    this.txFormatSelect.className = 'select';
    this.txFormatSelect.setAttribute('aria-label', 'Binary input format');
    for (const [val, lbl] of [
      ['hex', 'Hex'],
      ['dec', 'Decimal'],
      ['bin', 'Binary'],
      ['escape', 'Escaped ASCII'],
    ]) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = lbl;
      this.txFormatSelect.append(opt);
    }
    this.txFormatSelect.addEventListener('change', () => {
      this.updateCfg({ txFormat: this.txFormatSelect.value as BinaryTxFormat });
      this.updatePreview();
    });

    this.txPayloadInput = document.createElement('input');
    this.txPayloadInput.type = 'text';
    this.txPayloadInput.className = 'input payload';
    this.txPayloadInput.placeholder = 'e.g. AA 55 01 00';
    this.txPayloadInput.setAttribute('aria-label', 'Binary transmit payload');
    this.txPayloadInput.addEventListener('input', () => this.updatePreview());
    this.txPayloadInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        this.sendBuilder();
      }
    });

    this.checksumSelect = document.createElement('select');
    this.checksumSelect.className = 'select';
    this.checksumSelect.setAttribute('aria-label', 'Append checksum');
    for (const [val, lbl] of [
      ['none', 'No Checksum'],
      ['sum8', '+ Sum8'],
      ['xor8', '+ XOR8'],
      ['crc8', '+ CRC-8'],
      ['crc16_modbus', '+ CRC-16 Modbus'],
      ['crc16_ccitt', '+ CRC-16 CCITT'],
      ['crc32', '+ CRC-32 IEEE'],
    ]) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = lbl;
      this.checksumSelect.append(opt);
    }
    this.checksumSelect.addEventListener('change', () => {
      this.updateCfg({ checksumMode: this.checksumSelect.value as ChecksumMode });
      this.updatePreview();
    });

    this.presetNameInput = document.createElement('input');
    this.presetNameInput.type = 'text';
    this.presetNameInput.className = 'input sm';
    this.presetNameInput.style.width = '110px';
    this.presetNameInput.placeholder = 'Preset name';
    this.presetNameInput.setAttribute('aria-label', 'Preset name');

    const savePresetBtn = this.makeBtn('Save Preset', () => this.savePreset());
    const sendBtn = document.createElement('button');
    sendBtn.type = 'button';
    sendBtn.className = 'btn primary';
    sendBtn.textContent = 'Send Packet';
    sendBtn.addEventListener('click', () => this.sendBuilder());

    txRow.append(this.txFormatSelect, this.txPayloadInput, this.checksumSelect, this.presetNameInput, savePresetBtn, sendBtn);

    this.previewEl = document.createElement('div');
    this.previewEl.className = 'binary-preview';

    this.presetBar = document.createElement('div');
    this.presetBar.className = 'preset-bar';

    txPanel.append(txRow, this.previewEl, this.presetBar);

    this.el.append(bar, this.viewport, this.inspectorEl, txPanel);
  }

  private makeBtn(label: string, onClick: () => void): HTMLButtonElement {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn sm';
    b.textContent = label;
    b.addEventListener('click', onClick);
    return b;
  }

  private currentCfg(): BinaryConfig | null {
    const port = this.state.selectedPort;
    if (!port) return null;
    return this.state.getProfile(port.key).binary;
  }

  private updateCfg(patch: Partial<BinaryConfig>): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    this.cb.onConfigChange({ ...cfg, ...patch });
  }

  private syncFrameInputs(): void {
    const cfg = this.currentCfg();
    const mode = cfg?.frameMode ?? 'stream';
    this.timeoutInput.hidden = mode !== 'timeout';
    this.delimInput.hidden = mode !== 'delimiter';
  }

  syncControls(): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    this.bytesPerRowSelect.value = String(cfg.bytesPerRow);
    this.frameModeSelect.value = cfg.frameMode;
    this.timeoutInput.value = String(cfg.frameTimeoutMs);
    this.delimInput.value = cfg.frameDelimiterHex;
    this.txFormatSelect.value = cfg.txFormat;
    this.checksumSelect.value = cfg.checksumMode;
    this.syncFrameInputs();
    this.updatePreview();
    this.renderPresets();
  }

  rebuildFromState(): void {
    if (this.appendTimer !== null) {
      window.clearTimeout(this.appendTimer);
      this.appendTimer = null;
    }
    this.syncControls();
    this.frames = [];
    this.flatBytes = [];
    this.selStart = -1;
    this.selEnd = -1;

    const port = this.state.selectedPort;
    if (!port) {
      this.renderRows();
      this.renderInspector();
      return;
    }
    const cfg = this.state.getProfile(port.key).binary;
    const chunks = this.state.getBuffer(port.key).chunks;
    this.frames = this.groupFrames(chunks, cfg);
    for (const f of this.frames) {
      for (const b of f.bytes) this.flatBytes.push(b);
    }
    this.renderRows();
    this.renderInspector();
  }

  appendChunks(chunks: DecodedChunk[]): void {
    if (this.el.hidden || chunks.length === 0) return;
    if (this.appendTimer !== null) return;
    this.appendTimer = window.setTimeout(() => {
      this.appendTimer = null;
      if (this.el.hidden) return;
      const port = this.state.selectedPort;
      if (!port) return;
      const cfg = this.state.getProfile(port.key).binary;
      const bufChunks = this.state.getBuffer(port.key).chunks;
      this.frames = this.groupFrames(bufChunks, cfg);
      this.flatBytes = [];
      for (const f of this.frames) {
        for (const b of f.bytes) this.flatBytes.push(b);
      }
      this.renderRows();
      this.viewport.scrollTop = this.viewport.scrollHeight;
    }, 100);
  }

  private groupFrames(chunks: DecodedChunk[], cfg: BinaryConfig): HexFrame[] {
    const frames: HexFrame[] = [];
    let offset = 0;

    if (cfg.frameMode === 'stream') {
      const bpr = cfg.bytesPerRow || 16;
      for (const ch of chunks) {
        for (let i = 0; i < ch.bytes.length; i += bpr) {
          const slice = ch.bytes.subarray(i, i + bpr);
          frames.push({ direction: ch.direction, timestampMs: ch.timestampMs, offset, bytes: slice });
          offset += slice.length;
        }
      }
      return frames;
    }

    if (cfg.frameMode === 'timeout') {
      const gap = cfg.frameTimeoutMs || 25;
      let curDir: 'rx' | 'tx' | null = null;
      let curTs = 0;
      let curBytes: number[] = [];
      const flush = () => {
        if (curBytes.length === 0 || !curDir) return;
        frames.push({ direction: curDir, timestampMs: curTs, offset, bytes: new Uint8Array(curBytes) });
        offset += curBytes.length;
        curBytes = [];
      };
      for (const ch of chunks) {
        if (curDir !== null && (ch.direction !== curDir || ch.timestampMs - curTs > gap)) {
          flush();
        }
        curDir = ch.direction;
        curTs = ch.timestampMs;
        for (const b of ch.bytes) curBytes.push(b);
      }
      flush();
      return frames;
    }

    // Delimiter mode
    const parsed = parseBytes('hex', cfg.frameDelimiterHex || '0A');
    const delim = parsed.error === null && parsed.bytes.length > 0 ? parsed.bytes : new Uint8Array([0x0a]);
    let curDir: 'rx' | 'tx' | null = null;
    let curTs = 0;
    let curBytes: number[] = [];
    const endsWithDelim = () => {
      if (curBytes.length < delim.length) return false;
      for (let i = 0; i < delim.length; i++) {
        if (curBytes[curBytes.length - delim.length + i] !== delim[i]) return false;
      }
      return true;
    };
    const flush = () => {
      if (curBytes.length === 0 || !curDir) return;
      frames.push({ direction: curDir, timestampMs: curTs, offset, bytes: new Uint8Array(curBytes) });
      offset += curBytes.length;
      curBytes = [];
    };
    for (const ch of chunks) {
      if (curDir !== null && ch.direction !== curDir) flush();
      curDir = ch.direction;
      curTs = ch.timestampMs;
      for (const b of ch.bytes) {
        curBytes.push(b);
        if (endsWithDelim()) flush();
      }
    }
    flush();
    return frames;
  }

  private renderRows(): void {
    this.viewport.textContent = '';
    const cfg = this.currentCfg();
    const bpr = cfg?.bytesPerRow || 16;

    if (this.frames.length === 0) {
      const empty = document.createElement('div');
      empty.style.padding = '20px';
      empty.style.color = 'var(--text-muted)';
      empty.textContent = 'No binary data received yet.';
      this.viewport.append(empty);
      return;
    }

    const lo = Math.min(this.selStart, this.selEnd);
    const hi = Math.max(this.selStart, this.selEnd);
    const hasSel = this.selStart >= 0 && this.selEnd >= 0;

    // Limit rendered DOM rows to the latest 300 frames for responsiveness.
    const visible = this.frames.length > 300 ? this.frames.slice(-300) : this.frames;
    const frag = document.createDocumentFragment();

    for (const frame of visible) {
      for (let start = 0; start < frame.bytes.length; start += bpr) {
        const slice = frame.bytes.subarray(start, start + bpr);
        const row = document.createElement('div');
        row.className = frame.direction === 'tx' ? 'hex-row tx' : 'hex-row';

        const off = document.createElement('span');
        off.className = 'hex-offset';
        off.textContent = cfg?.frameMode === 'stream'
          ? (frame.offset + start).toString(16).toUpperCase().padStart(8, '0')
          : formatTimestamp(frame.timestampMs);

        const dir = document.createElement('span');
        dir.className = 'hex-dir';
        dir.textContent = frame.direction.toUpperCase();

        const bytesWrap = document.createElement('span');
        bytesWrap.className = 'hex-bytes';

        const asciiWrap = document.createElement('span');
        asciiWrap.className = 'hex-ascii';

        for (let i = 0; i < bpr; i++) {
          if (i < slice.length) {
            const globalIdx = frame.offset + start + i;
            const b = slice[i];
            const span = document.createElement('span');
            span.className = 'hex-byte';
            if (i === Math.floor(bpr / 2) - 1) span.classList.add('gap-after');
            if (hasSel && globalIdx >= lo && globalIdx <= hi) span.classList.add('selected');
            span.textContent = b.toString(16).toUpperCase().padStart(2, '0');
            span.addEventListener('mousedown', (e) => {
              e.preventDefault();
              this.dragging = true;
              this.selStart = globalIdx;
              this.selEnd = globalIdx;
              this.renderSelectionOnly();
              this.renderInspector();
            });
            span.addEventListener('mouseenter', () => {
              if (!this.dragging) return;
              this.selEnd = globalIdx;
              this.renderSelectionOnly();
              this.renderInspector();
            });
            span.dataset.idx = String(globalIdx);
            bytesWrap.append(span);

            const ch = document.createElement('span');
            ch.className = 'hex-ascii-ch';
            ch.dataset.idx = String(globalIdx);
            if (hasSel && globalIdx >= lo && globalIdx <= hi) ch.classList.add('selected');
            ch.textContent = b >= 0x20 && b <= 0x7e ? String.fromCharCode(b) : '.';
            asciiWrap.append(ch);
          } else {
            const pad = document.createElement('span');
            pad.className = 'hex-byte';
            if (i === Math.floor(bpr / 2) - 1) pad.classList.add('gap-after');
            pad.textContent = '  ';
            pad.style.pointerEvents = 'none';
            bytesWrap.append(pad);
          }
        }

        row.append(off, dir, bytesWrap, asciiWrap);
        frag.append(row);
      }
    }

    this.viewport.append(frag);
  }

  private renderSelectionOnly(): void {
    const lo = Math.min(this.selStart, this.selEnd);
    const hi = Math.max(this.selStart, this.selEnd);
    const hasSel = this.selStart >= 0 && this.selEnd >= 0;
    for (const el of this.viewport.querySelectorAll<HTMLElement>('[data-idx]')) {
      const idx = parseInt(el.dataset.idx ?? '-1', 10);
      el.classList.toggle('selected', hasSel && idx >= lo && idx <= hi);
    }
  }

  private renderInspector(): void {
    if (this.selStart < 0 || this.selEnd < 0) {
      this.inspectorEl.textContent = 'Click or drag across bytes above to inspect values (u8/i8/u16/u32/f32/f64 LE & BE, CRC).';
      return;
    }
    const lo = Math.min(this.selStart, this.selEnd);
    const hi = Math.max(this.selStart, this.selEnd);
    const slice = new Uint8Array(this.flatBytes.slice(lo, Math.min(hi + 1, lo + 256)));
    const info = inspectBytes(slice);
    if (!info) return;

    this.inspectorEl.textContent = '';
    const items: Array<[string, string]> = [
      ['Len', `${slice.length} B`],
      ['Hex', info.hex.slice(0, 48)],
      ['Bin', info.bin],
      ['u8', String(info.u8)],
      ['i8', String(info.i8)],
    ];
    if (info.u16le !== undefined) {
      items.push(['u16 LE/BE', `${info.u16le} / ${info.u16be}`]);
      items.push(['i16 LE/BE', `${info.i16le} / ${info.i16be}`]);
    }
    if (info.u32le !== undefined) {
      items.push(['u32 LE/BE', `${info.u32le} / ${info.u32be}`]);
      items.push(['f32 LE/BE', `${info.f32le} / ${info.f32be}`]);
    }
    if (info.f64le !== undefined) {
      items.push(['f64 LE/BE', `${info.f64le} / ${info.f64be}`]);
    }
    items.push(['Sum8', info.sum8], ['XOR8', info.xor8], ['CRC16-Modbus', info.crc16Modbus], ['CRC32', info.crc32]);

    for (const [k, v] of items) {
      const item = document.createElement('span');
      item.className = 'insp-item';
      const lbl = document.createElement('span');
      lbl.className = 'insp-label';
      lbl.textContent = k + ':';
      const val = document.createElement('span');
      val.textContent = v;
      item.append(lbl, val);
      this.inspectorEl.append(item);
    }
  }

  private updatePreview(): void {
    const fmt = this.txFormatSelect.value as BinaryTxFormat;
    const csum = this.checksumSelect.value as ChecksumMode;
    const res = parseBytes(fmt, this.txPayloadInput.value);
    if (res.error) {
      this.previewEl.className = 'binary-preview err';
      this.previewEl.textContent = `Error: ${res.error}`;
      return;
    }
    if (res.bytes.length === 0) {
      this.previewEl.className = 'binary-preview';
      this.previewEl.textContent = 'Preview: enter bytes to inspect wire frame.';
      return;
    }
    const framed = appendChecksum(res.bytes, csum);
    this.previewEl.className = 'binary-preview';
    this.previewEl.textContent = `Wire (${framed.length} B): ${bytesToHex(framed)}`;
  }

  private sendBuilder(): void {
    const fmt = this.txFormatSelect.value as BinaryTxFormat;
    const csum = this.checksumSelect.value as ChecksumMode;
    const payload = this.txPayloadInput.value;
    const res = parseBytes(fmt, payload);
    if (res.error || res.bytes.length === 0) {
      this.updatePreview();
      return;
    }
    this.cb.onSendBinary(fmt, payload, csum);
  }

  private savePreset(): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    const payload = this.txPayloadInput.value.trim();
    if (!payload) return;
    const fmt = this.txFormatSelect.value as BinaryTxFormat;
    const csum = this.checksumSelect.value as ChecksumMode;
    const name = this.presetNameInput.value.trim() || `Packet ${cfg.packets.length + 1}`;
    const preset: PacketPreset = {
      id: `pkt_${Date.now()}`,
      name,
      format: fmt,
      payload,
      checksumMode: csum,
      description: '',
    };
    this.presetNameInput.value = '';
    this.updateCfg({ packets: [...cfg.packets, preset] });
    this.renderPresets();
  }

  private renderPresets(): void {
    this.presetBar.textContent = '';
    const cfg = this.currentCfg();
    if (!cfg || cfg.packets.length === 0) return;

    const lbl = document.createElement('span');
    lbl.className = 'field-label';
    lbl.textContent = 'Presets:';
    this.presetBar.append(lbl);

    for (const pkt of cfg.packets) {
      const chip = document.createElement('span');
      chip.className = 'preset-chip';
      const sendBtn = document.createElement('button');
      sendBtn.type = 'button';
      sendBtn.textContent = pkt.name;
      sendBtn.title = `[${pkt.format}] ${pkt.payload} (${pkt.checksumMode})`;
      sendBtn.addEventListener('click', () => {
        this.txFormatSelect.value = pkt.format;
        this.txPayloadInput.value = pkt.payload;
        this.checksumSelect.value = pkt.checksumMode;
        this.updatePreview();
        this.cb.onSendBinary(pkt.format, pkt.payload, pkt.checksumMode);
      });
      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'del';
      delBtn.textContent = '×';
      delBtn.title = `Delete preset "${pkt.name}"`;
      delBtn.addEventListener('click', () => {
        const cur = this.currentCfg();
        if (!cur) return;
        this.updateCfg({ packets: cur.packets.filter((p) => p.id !== pkt.id) });
        this.renderPresets();
      });
      chip.append(sendBtn, delBtn);
      this.presetBar.append(chip);
    }
  }
}
