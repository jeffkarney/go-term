import type { AppState, DecodedChunk } from '../state';
import type { LineEndingMode, TerminalConfig, TimestampMode } from '../types';
import { type AnsiStyle, defaultAnsiStyle, parseAnsi, stripAnsi } from '../utils/ansi';
import { formatDelta, formatTimestamp, visualizeControlChars } from '../utils/format';

export interface TerminalCallbacks {
  onConfigChange: (cfg: TerminalConfig) => void;
  onSendText: (text: string, lineEnding: LineEndingMode) => void;
  onSendRaw: (data: Uint8Array) => void;
  onClear: () => void;
  onSaveLog: (content: string) => void;
}

interface TermLineRecord {
  direction: 'rx' | 'tx';
  text: string;
  timestampMs: number;
  prevTsMs: number | null;
  startStyle: AnsiStyle;
  el: HTMLElement;
}

export class TerminalComponent {
  readonly el: HTMLElement;
  private readonly viewport: HTMLElement;
  private readonly searchBar: HTMLElement;
  private readonly searchInput: HTMLInputElement;
  private readonly searchCountEl: HTMLElement;
  private readonly jumpBtn: HTMLButtonElement;
  private readonly tsSelect: HTMLSelectElement;
  private readonly echoCheck: HTMLInputElement;
  private readonly wrapCheck: HTMLInputElement;
  private readonly autoScrollCheck: HTMLInputElement;
  private readonly ansiCheck: HTMLInputElement;
  private readonly ctrlCheck: HTMLInputElement;
  private readonly directTypeCheck: HTMLInputElement;
  private readonly typingPill: HTMLElement;
  private readonly cursorEl: HTMLElement;
  private readonly txInput: HTMLInputElement;
  private readonly lineEndingSelect: HTMLSelectElement;
  private readonly repeatCheck: HTMLInputElement;
  private readonly repeatIntervalInput: HTMLInputElement;
  private readonly state: AppState;
  private readonly cb: TerminalCallbacks;

  private decoder = new TextDecoder('utf-8', { fatal: false });
  private lines: TermLineRecord[] = [];
  private activeRxLine: TermLineRecord | null = null;
  private activeRxStyle: AnsiStyle = defaultAnsiStyle();
  private rxCursorCol = 0;
  private lastTsMs: number | null = null;
  private viewportFocused = false;
  private historyIdx = -1;
  private draftText = '';
  private repeatTimer: number | null = null;
  private pendingChunks: DecodedChunk[] = [];
  private rafScheduled = false;
  private searchQuery = '';

  constructor(state: AppState, cb: TerminalCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('section');
    this.el.className = 'tabpanel split-term';
    this.el.id = 'panel-terminal';
    this.el.setAttribute('role', 'tabpanel');
    this.el.setAttribute('aria-labelledby', 'tab-terminal');

    // Action bar
    const bar = document.createElement('div');
    bar.className = 'panel-bar';

    this.tsSelect = document.createElement('select');
    this.tsSelect.className = 'select sm';
    this.tsSelect.setAttribute('aria-label', 'Timestamps mode');
    for (const [val, label] of [
      ['off', 'No TS'],
      ['wall', 'TS: Wall'],
      ['delta', 'TS: Delta'],
    ]) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = label;
      this.tsSelect.append(opt);
    }
    this.tsSelect.addEventListener('change', () => {
      const cfg = this.currentCfg();
      if (!cfg) return;
      if (this.tsSelect.value === 'off') {
        this.cb.onConfigChange({ ...cfg, showTimestamps: false });
      } else {
        this.cb.onConfigChange({
          ...cfg,
          showTimestamps: true,
          timestampMode: this.tsSelect.value as TimestampMode,
        });
      }
      this.rebuildFromState();
    });

    const mkCheck = (label: string, onChange: (checked: boolean) => void) => {
      const lbl = document.createElement('label');
      lbl.className = 'check-label';
      const input = document.createElement('input');
      input.type = 'checkbox';
      input.addEventListener('change', () => onChange(input.checked));
      lbl.append(input, document.createTextNode(label));
      return { lbl, input };
    };

    const echo = mkCheck('Echo', (v) => this.updateCfg({ localEcho: v }));
    this.echoCheck = echo.input;
    const wrap = mkCheck('Wrap', (v) => {
      this.updateCfg({ wordWrap: v });
      this.viewport.classList.toggle('wrap', v);
    });
    this.wrapCheck = wrap.input;
    const auto = mkCheck('Auto-scroll', (v) => {
      this.updateCfg({ autoScroll: v });
      if (v) this.scrollToBottom();
    });
    this.autoScrollCheck = auto.input;
    const ansi = mkCheck('ANSI', (v) => {
      this.updateCfg({ ansiColors: v });
      this.rebuildFromState();
    });
    this.ansiCheck = ansi.input;
    const ctrl = mkCheck('Ctrl chars', (v) => {
      this.updateCfg({ showControlChars: v });
      this.rebuildFromState();
    });
    this.ctrlCheck = ctrl.input;
    const direct = mkCheck('Direct type', (v) => {
      this.updateCfg({ directTyping: v, rawKeyMode: v });
      this.syncCursorAndPill();
    });
    direct.lbl.title = 'Click inside the terminal output to type directly like a terminal emulator';
    this.directTypeCheck = direct.input;

    this.typingPill = document.createElement('span');
    this.typingPill.className = 'typing-pill';
    this.typingPill.textContent = 'Click terminal to type';

    const spacer = document.createElement('span');
    spacer.className = 'panel-bar-spacer';

    const fontDown = this.makeBtn('A-', 'Decrease font size', () => {
      const cfg = this.currentCfg();
      if (cfg) this.updateCfg({ fontSize: Math.max(9, cfg.fontSize - 1) });
      this.applyFontSize();
    });
    const fontUp = this.makeBtn('A+', 'Increase font size', () => {
      const cfg = this.currentCfg();
      if (cfg) this.updateCfg({ fontSize: Math.min(28, cfg.fontSize + 1) });
      this.applyFontSize();
    });
    const findBtn = this.makeBtn('Find', 'Search terminal (Ctrl+F)', () => this.toggleSearch());
    const copyBtn = this.makeBtn('Copy', 'Copy terminal log to clipboard', () => void this.copyAll());
    const saveBtn = this.makeBtn('Save', 'Save terminal log to file', () => this.cb.onSaveLog(this.exportPlainText()));
    const clearBtn = this.makeBtn('Clear', 'Clear terminal buffer', () => {
      this.clearView();
      this.cb.onClear();
    });

    bar.append(
      this.tsSelect,
      echo.lbl,
      wrap.lbl,
      auto.lbl,
      ansi.lbl,
      ctrl.lbl,
      direct.lbl,
      this.typingPill,
      spacer,
      fontDown,
      fontUp,
      findBtn,
      copyBtn,
      saveBtn,
      clearBtn
    );

    // Search bar
    this.searchBar = document.createElement('div');
    this.searchBar.className = 'terminal-search';
    this.searchBar.hidden = true;
    this.searchInput = document.createElement('input');
    this.searchInput.type = 'search';
    this.searchInput.className = 'input sm';
    this.searchInput.placeholder = 'Search terminal output…';
    this.searchInput.style.flex = '1';
    this.searchInput.addEventListener('input', () => {
      this.searchQuery = this.searchInput.value;
      this.applySearchHighlights();
    });
    this.searchInput.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') this.toggleSearch(false);
    });
    this.searchCountEl = document.createElement('span');
    this.searchCountEl.style.fontSize = '11px';
    this.searchCountEl.style.color = 'var(--text-muted)';
    const closeSearch = this.makeBtn('Close', 'Close search', () => this.toggleSearch(false));
    this.searchBar.append(this.searchInput, this.searchCountEl, closeSearch);

    // Viewport
    const wrapDiv = document.createElement('div');
    wrapDiv.className = 'terminal-wrap';

    this.cursorEl = document.createElement('span');
    this.cursorEl.className = 'term-cursor';
    this.cursorEl.setAttribute('aria-hidden', 'true');

    this.viewport = document.createElement('div');
    this.viewport.className = 'terminal-viewport scroller';
    this.viewport.tabIndex = 0;
    this.viewport.setAttribute('aria-label', 'Serial terminal output (click to type directly)');
    this.viewport.addEventListener('scroll', () => {
      const atBottom = this.viewport.scrollHeight - this.viewport.scrollTop - this.viewport.clientHeight < 28;
      this.jumpBtn.hidden = atBottom;
    });
    this.viewport.addEventListener('click', () => {
      const sel = window.getSelection();
      if (sel && sel.toString().length > 0) return;
      this.viewport.focus();
    });
    this.viewport.addEventListener('focus', () => {
      this.viewportFocused = true;
      this.syncCursorAndPill();
    });
    this.viewport.addEventListener('blur', () => {
      this.viewportFocused = false;
      this.syncCursorAndPill();
    });
    this.viewport.addEventListener('keydown', (e) => this.handleDirectKeydown(e));
    this.viewport.addEventListener('paste', (e) => this.handleDirectPaste(e));

    this.jumpBtn = document.createElement('button');
    this.jumpBtn.type = 'button';
    this.jumpBtn.className = 'btn primary sm jump-latest';
    this.jumpBtn.hidden = true;
    this.jumpBtn.textContent = '↓ Jump to Latest';
    this.jumpBtn.addEventListener('click', () => this.scrollToBottom());

    wrapDiv.append(this.viewport, this.jumpBtn);

    // Bottom TX composer
    const composer = document.createElement('div');
    composer.className = 'tx-composer';

    this.txInput = document.createElement('input');
    this.txInput.type = 'text';
    this.txInput.className = 'input';
    this.txInput.placeholder = 'Send command… (Up/Down history, Enter to send)';
    this.txInput.setAttribute('aria-label', 'Terminal transmit input');
    this.txInput.addEventListener('keydown', (e) => this.handleComposerKey(e));

    this.lineEndingSelect = document.createElement('select');
    this.lineEndingSelect.className = 'select';
    this.lineEndingSelect.setAttribute('aria-label', 'Line ending');
    for (const [val, label] of [
      ['lf', 'LF (\\n)'],
      ['crlf', 'CRLF (\\r\\n)'],
      ['cr', 'CR (\\r)'],
      ['none', 'None'],
    ]) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = label;
      this.lineEndingSelect.append(opt);
    }
    this.lineEndingSelect.addEventListener('change', () => {
      this.updateCfg({ lineEnding: this.lineEndingSelect.value as LineEndingMode });
    });

    const repeatLabel = document.createElement('label');
    repeatLabel.className = 'check-label';
    this.repeatCheck = document.createElement('input');
    this.repeatCheck.type = 'checkbox';
    this.repeatCheck.addEventListener('change', () => {
      this.updateCfg({ repeatEnabled: this.repeatCheck.checked });
      this.syncRepeatTimer();
    });
    repeatLabel.append(this.repeatCheck, document.createTextNode('Repeat'));

    this.repeatIntervalInput = document.createElement('input');
    this.repeatIntervalInput.type = 'number';
    this.repeatIntervalInput.className = 'input sm mono';
    this.repeatIntervalInput.style.width = '68px';
    this.repeatIntervalInput.min = '20';
    this.repeatIntervalInput.max = '60000';
    this.repeatIntervalInput.title = 'Repeat interval in milliseconds';
    this.repeatIntervalInput.addEventListener('change', () => {
      const ms = Math.max(20, parseInt(this.repeatIntervalInput.value, 10) || 1000);
      this.repeatIntervalInput.value = String(ms);
      this.updateCfg({ repeatIntervalMs: ms });
      this.syncRepeatTimer();
    });

    const msSuffix = document.createElement('span');
    msSuffix.style.fontSize = '11px';
    msSuffix.style.color = 'var(--text-muted)';
    msSuffix.textContent = 'ms';

    const sendBtn = document.createElement('button');
    sendBtn.type = 'button';
    sendBtn.className = 'btn primary';
    sendBtn.textContent = 'Send';
    sendBtn.addEventListener('click', () => this.submitComposer());

    composer.append(
      this.txInput,
      this.lineEndingSelect,
      repeatLabel,
      this.repeatIntervalInput,
      msSuffix,
      sendBtn
    );

    this.el.append(bar, this.searchBar, wrapDiv, composer);
  }

  private makeBtn(text: string, title: string, onClick: () => void): HTMLButtonElement {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn sm';
    b.textContent = text;
    b.title = title;
    b.addEventListener('click', onClick);
    return b;
  }

  private currentCfg(): TerminalConfig | null {
    const port = this.state.selectedPort;
    if (!port) return null;
    return this.state.getProfile(port.key).terminal;
  }

  private updateCfg(patch: Partial<TerminalConfig>): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    this.cb.onConfigChange({ ...cfg, ...patch });
  }

  syncControls(): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    this.tsSelect.value = cfg.showTimestamps ? cfg.timestampMode : 'off';
    this.echoCheck.checked = cfg.localEcho;
    this.wrapCheck.checked = cfg.wordWrap;
    this.viewport.classList.toggle('wrap', cfg.wordWrap);
    this.autoScrollCheck.checked = cfg.autoScroll;
    this.ansiCheck.checked = cfg.ansiColors;
    this.ctrlCheck.checked = cfg.showControlChars;
    this.directTypeCheck.checked = cfg.directTyping ?? true;
    this.lineEndingSelect.value = cfg.lineEnding;
    this.repeatCheck.checked = cfg.repeatEnabled;
    this.repeatIntervalInput.value = String(cfg.repeatIntervalMs);
    this.applyFontSize();
    this.syncRepeatTimer();
    this.syncCursorAndPill();
  }

  private syncCursorAndPill(): void {
    const cfg = this.currentCfg();
    const enabled = cfg ? (cfg.directTyping ?? true) : true;
    const live = this.viewportFocused && enabled;
    this.typingPill.classList.toggle('live', live);
    this.typingPill.textContent = !enabled
      ? 'Direct typing off'
      : live
        ? 'Typing live'
        : 'Click terminal to type';
    if (live) {
      this.placeCursor();
    } else {
      this.cursorEl.remove();
    }
  }

  private placeCursor(): void {
    const cfg = this.currentCfg();
    if (!this.viewportFocused || (cfg && !(cfg.directTyping ?? true))) {
      this.cursorEl.remove();
      return;
    }
    const target = this.activeRxLine?.el ?? this.lines[this.lines.length - 1]?.el ?? this.viewport;
    target.append(this.cursorEl);
  }

  private applyFontSize(): void {
    const cfg = this.currentCfg();
    this.viewport.style.fontSize = `${cfg?.fontSize ?? 13}px`;
  }

  toggleSearch(force?: boolean): void {
    const show = force !== undefined ? force : this.searchBar.hidden;
    this.searchBar.hidden = !show;
    if (show) {
      this.searchInput.focus();
      this.searchInput.select();
    } else {
      this.searchQuery = '';
      this.searchInput.value = '';
      this.applySearchHighlights();
    }
  }

  clearView(): void {
    this.cursorEl.remove();
    this.viewport.textContent = '';
    this.lines = [];
    this.activeRxLine = null;
    this.activeRxStyle = defaultAnsiStyle();
    this.rxCursorCol = 0;
    this.lastTsMs = null;
    this.pendingChunks = [];
    this.decoder = new TextDecoder('utf-8', { fatal: false });
    this.jumpBtn.hidden = true;
    this.placeCursor();
  }

  rebuildFromState(): void {
    this.syncControls();
    this.clearView();
    const port = this.state.selectedPort;
    if (!port) return;
    const buf = this.state.getBuffer(port.key);
    this.processChunks(buf.chunks);
    if (this.searchQuery) this.applySearchHighlights();
    if (this.currentCfg()?.autoScroll) this.scrollToBottom();
  }

  enqueueChunks(chunks: DecodedChunk[]): void {
    if (chunks.length === 0) return;
    this.pendingChunks.push(...chunks);
    if (!this.rafScheduled) {
      this.rafScheduled = true;
      requestAnimationFrame(() => {
        this.rafScheduled = false;
        const batch = this.pendingChunks;
        this.pendingChunks = [];
        this.processChunks(batch);
      });
    }
  }

  private processChunks(chunks: DecodedChunk[]): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    const maxLines = cfg.maxLines || 10000;
    const shouldStick = cfg.autoScroll &&
      this.viewport.scrollHeight - this.viewport.scrollTop - this.viewport.clientHeight < 40;

    for (const chunk of chunks) {
      if (chunk.direction === 'tx') {
        if (!cfg.localEcho) continue;
        const text = this.decoder.decode(chunk.bytes);
        if (this.activeRxLine && text.length <= 2 && !text.includes('\n')) {
          if (text === '\x7f' || text === '\b') {
            this.backspaceActiveLine(cfg);
          } else if (text === '\r') {
            this.activeRxLine = null;
            this.rxCursorCol = 0;
          } else {
            this.writeToActiveRxLine(text, chunk.timestampMs, cfg);
          }
        } else {
          this.activeRxLine = null;
          this.rxCursorCol = 0;
          this.appendLine('tx', text, chunk.timestampMs);
        }
        continue;
      }

      const decoded = this.decoder.decode(chunk.bytes, { stream: true });
      // Split out ANSI clear-screen / clear-to-EOL controls, CRLF, LF, CR, and BS.
      const tokens = decoded.split(/(\x1b\[[0-9;]*[JK]|\r\n|\n|\r|\b)/);
      for (const tok of tokens) {
        if (tok === '') continue;
        if (tok === '\x1b[2J' || tok === '\x1b[3J') {
          this.clearView();
          continue;
        }
        if (tok === '\x1b[K' || tok === '\x1b[0K') {
          if (this.activeRxLine) {
            this.activeRxLine.text = this.activeRxLine.text.slice(0, this.rxCursorCol);
            this.renderLineContent(this.activeRxLine, cfg, true);
          }
          continue;
        }
        if (tok === '\r\n' || tok === '\n') {
          if (cfg.showControlChars && this.activeRxLine) {
            this.activeRxLine.text += tok;
            this.renderLineContent(this.activeRxLine, cfg, true);
          }
          this.activeRxLine = null;
          this.rxCursorCol = 0;
          continue;
        }
        if (tok === '\r') {
          // Bare CR returns cursor to column 0 for line overwrite (progress bars, prompts).
          this.rxCursorCol = 0;
          if (!this.activeRxLine) {
            this.activeRxLine = this.appendLine('rx', '', chunk.timestampMs);
          }
          continue;
        }
        if (tok === '\b') {
          this.backspaceActiveLine(cfg);
          continue;
        }
        this.writeToActiveRxLine(tok, chunk.timestampMs, cfg);
      }
    }

    while (this.lines.length > maxLines) {
      const removed = this.lines.shift()!;
      removed.el.remove();
    }

    this.placeCursor();
    if (shouldStick || (cfg.autoScroll && this.jumpBtn.hidden)) {
      this.scrollToBottom();
    }
  }

  private writeToActiveRxLine(tok: string, tsMs: number, cfg: TerminalConfig): void {
    if (!this.activeRxLine) {
      this.activeRxLine = this.appendLine('rx', tok, tsMs);
      this.rxCursorCol = tok.length;
      return;
    }
    const existing = this.activeRxLine.text;
    if (this.rxCursorCol >= existing.length) {
      this.activeRxLine.text = existing + tok;
    } else if (tok.includes('\x1b')) {
      this.activeRxLine.text = tok + existing.slice(tok.length);
    } else {
      this.activeRxLine.text = existing.slice(0, this.rxCursorCol) + tok + existing.slice(this.rxCursorCol + tok.length);
    }
    this.rxCursorCol += tok.length;
    this.renderLineContent(this.activeRxLine, cfg, true);
  }

  private backspaceActiveLine(cfg: TerminalConfig): void {
    if (!this.activeRxLine || this.activeRxLine.text.length === 0) return;
    if (this.rxCursorCol > 0) {
      this.rxCursorCol--;
    }
    this.activeRxLine.text = this.activeRxLine.text.slice(0, -1);
    this.renderLineContent(this.activeRxLine, cfg, true);
  }

  private appendLine(direction: 'rx' | 'tx', text: string, tsMs: number): TermLineRecord {
    const el = document.createElement('div');
    el.className = direction === 'tx' ? 'term-line tx' : 'term-line';
    const rec: TermLineRecord = {
      direction,
      text,
      timestampMs: tsMs,
      prevTsMs: this.lastTsMs,
      startStyle: direction === 'rx' ? { ...this.activeRxStyle } : defaultAnsiStyle(),
      el,
    };
    this.lastTsMs = tsMs;
    const cfg = this.currentCfg();
    if (cfg) {
      this.renderLineContent(rec, cfg, direction === 'rx');
    }
    this.viewport.append(el);
    this.lines.push(rec);
    return rec;
  }

  private renderLineContent(rec: TermLineRecord, cfg: TerminalConfig, updateActiveStyle = false): void {
    rec.el.textContent = '';

    if (cfg.showTimestamps) {
      const ts = document.createElement('span');
      ts.className = 'term-ts';
      if (cfg.timestampMode === 'delta') {
        ts.textContent = `[${formatDelta(rec.timestampMs, rec.prevTsMs)}]`;
      } else {
        ts.textContent = `[${formatTimestamp(rec.timestampMs)}]`;
      }
      rec.el.append(ts);
    }

    if (rec.direction === 'tx') {
      const dir = document.createElement('span');
      dir.className = 'term-dir';
      dir.textContent = '»';
      rec.el.append(dir);
    }

    const displayText = cfg.showControlChars ? visualizeControlChars(rec.text) : rec.text;

    if (cfg.ansiColors && rec.direction === 'rx') {
      const { spans, endStyle } = parseAnsi(displayText, rec.startStyle);
      if (updateActiveStyle) {
        this.activeRxStyle = endStyle;
      }
      for (const s of spans) {
        const spanEl = document.createElement('span');
        spanEl.textContent = s.text;
        if (s.style.inverse) {
          spanEl.style.background = s.style.fg ?? 'var(--text)';
          spanEl.style.color = s.style.bg ?? 'var(--bg-term)';
        } else {
          if (s.style.fg) spanEl.style.color = s.style.fg;
          if (s.style.bg) spanEl.style.background = s.style.bg;
        }
        if (s.style.bold) spanEl.style.fontWeight = '700';
        if (s.style.dim) spanEl.style.opacity = '0.65';
        if (s.style.italic) spanEl.style.fontStyle = 'italic';
        if (s.style.underline) spanEl.style.textDecoration = 'underline';
        rec.el.append(spanEl);
      }
    } else {
      rec.el.append(document.createTextNode(stripAnsi(displayText)));
    }
  }

  private applySearchHighlights(): void {
    const q = this.searchQuery.trim().toLowerCase();
    const cfg = this.currentCfg();
    if (!cfg) return;
    let matches = 0;

    for (const rec of this.lines) {
      if (!q) {
        this.renderLineContent(rec, cfg);
        continue;
      }
      const plain = stripAnsi(rec.text);
      const lower = plain.toLowerCase();
      if (!lower.includes(q)) {
        this.renderLineContent(rec, cfg);
        continue;
      }
      rec.el.textContent = '';
      if (cfg.showTimestamps) {
        const ts = document.createElement('span');
        ts.className = 'term-ts';
        ts.textContent = `[${formatTimestamp(rec.timestampMs)}]`;
        rec.el.append(ts);
      }
      let idx = 0;
      let pos: number;
      while ((pos = lower.indexOf(q, idx)) !== -1) {
        if (pos > idx) rec.el.append(document.createTextNode(plain.slice(idx, pos)));
        const mark = document.createElement('mark');
        mark.textContent = plain.slice(pos, pos + q.length);
        rec.el.append(mark);
        matches++;
        idx = pos + q.length;
      }
      if (idx < plain.length) rec.el.append(document.createTextNode(plain.slice(idx)));
    }

    this.searchCountEl.textContent = q ? `${matches} match${matches === 1 ? '' : 'es'}` : '';
  }

  private scrollToBottom(): void {
    this.viewport.scrollTop = this.viewport.scrollHeight;
    this.jumpBtn.hidden = true;
  }

  private lineEndingSeq(mode: LineEndingMode): number[] {
    if (mode === 'crlf') return [0x0d, 0x0a];
    if (mode === 'lf') return [0x0a];
    return [0x0d];
  }

  private handleDirectPaste(e: ClipboardEvent): void {
    const cfg = this.currentCfg();
    if (!cfg || !(cfg.directTyping ?? true)) return;
    const raw = e.clipboardData?.getData('text/plain');
    if (!raw) return;
    e.preventDefault();
    const eol = cfg.lineEnding === 'crlf' ? '\r\n' : cfg.lineEnding === 'lf' ? '\n' : '\r';
    const normalized = raw.replace(/\r\n|\n|\r/g, eol);
    this.cb.onSendRaw(new TextEncoder().encode(normalized));
  }

  private handleDirectKeydown(e: KeyboardEvent): void {
    const cfg = this.currentCfg();
    if (!cfg || !(cfg.directTyping ?? true)) return;
    if (e.ctrlKey && e.shiftKey && e.key.toLowerCase() === 'c') return;
    if (e.ctrlKey && !e.shiftKey && e.key.toLowerCase() === 'f') return;
    if (e.ctrlKey && !e.shiftKey && e.key.toLowerCase() === 'l') return;
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'v') return;
    // Allow Ctrl+1/2/3/4 tab switching shortcuts.
    if (e.ctrlKey && !e.shiftKey && ['1', '2', '3', '4'].includes(e.key)) return;
    // Smart Ctrl+C: copy if text is selected, otherwise send interrupt (0x03).
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'c') {
      const sel = window.getSelection();
      if (sel && sel.toString().length > 0) return;
      e.preventDefault();
      this.cb.onSendRaw(new Uint8Array([0x03]));
      return;
    }

    let bytes: number[] | null = null;
    if (e.ctrlKey && !e.altKey && !e.metaKey && e.key.length === 1) {
      const code = e.key.toUpperCase().charCodeAt(0) - 64;
      if (code >= 1 && code <= 26) bytes = [code];
    } else if (e.key === 'Enter') {
      bytes = this.lineEndingSeq(cfg.lineEnding);
    } else if (e.key === 'Backspace') {
      bytes = [0x7f];
    } else if (e.key === 'Tab') {
      bytes = [0x09];
    } else if (e.key === 'Escape') {
      bytes = [0x1b];
    } else if (e.key === 'ArrowUp') {
      bytes = [0x1b, 0x5b, 0x41];
    } else if (e.key === 'ArrowDown') {
      bytes = [0x1b, 0x5b, 0x42];
    } else if (e.key === 'ArrowRight') {
      bytes = [0x1b, 0x5b, 0x43];
    } else if (e.key === 'ArrowLeft') {
      bytes = [0x1b, 0x5b, 0x44];
    } else if (e.key === 'Home') {
      bytes = [0x1b, 0x5b, 0x48];
    } else if (e.key === 'End') {
      bytes = [0x1b, 0x5b, 0x46];
    } else if (e.key === 'Delete') {
      bytes = [0x1b, 0x5b, 0x33, 0x7e];
    } else if (e.key === 'PageUp') {
      bytes = [0x1b, 0x5b, 0x35, 0x7e];
    } else if (e.key === 'PageDown') {
      bytes = [0x1b, 0x5b, 0x36, 0x7e];
    } else if (e.key.length === 1 && !e.metaKey && !e.altKey) {
      bytes = Array.from(new TextEncoder().encode(e.key));
    }

    if (bytes) {
      e.preventDefault();
      this.cb.onSendRaw(new Uint8Array(bytes));
    }
  }

  private handleComposerKey(e: KeyboardEvent): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    if (e.key === 'Enter') {
      e.preventDefault();
      this.submitComposer();
      return;
    }
    const hist = cfg.commandHistory;
    if (e.key === 'ArrowUp' && hist.length > 0) {
      e.preventDefault();
      if (this.historyIdx === -1) this.draftText = this.txInput.value;
      if (this.historyIdx < hist.length - 1) this.historyIdx++;
      this.txInput.value = hist[hist.length - 1 - this.historyIdx];
    } else if (e.key === 'ArrowDown' && this.historyIdx >= 0) {
      e.preventDefault();
      this.historyIdx--;
      this.txInput.value = this.historyIdx === -1 ? this.draftText : hist[hist.length - 1 - this.historyIdx];
    }
  }

  private submitComposer(): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    const text = this.txInput.value;
    this.cb.onSendText(text, cfg.lineEnding);

    if (text.trim() !== '') {
      const nextHist = cfg.commandHistory.filter((h) => h !== text);
      nextHist.push(text);
      if (nextHist.length > 200) nextHist.splice(0, nextHist.length - 200);
      this.updateCfg({ commandHistory: nextHist });
    }
    this.historyIdx = -1;
    this.draftText = '';
    if (!cfg.repeatEnabled) {
      this.txInput.value = '';
    }
  }

  private syncRepeatTimer(): void {
    if (this.repeatTimer !== null) {
      window.clearInterval(this.repeatTimer);
      this.repeatTimer = null;
    }
    const cfg = this.currentCfg();
    if (!cfg?.repeatEnabled) return;
    const ms = Math.max(20, cfg.repeatIntervalMs || 1000);
    this.repeatTimer = window.setInterval(() => {
      const curCfg = this.currentCfg();
      const port = this.state.selectedPort;
      if (!curCfg?.repeatEnabled || !port) return;
      if (!this.state.getStatus(port.key)?.connected) return;
      if (this.txInput.value === '' && curCfg.lineEnding === 'none') return;
      this.cb.onSendText(this.txInput.value, curCfg.lineEnding);
    }, ms);
  }

  exportPlainText(): string {
    return this.lines.map((l) => stripAnsi(l.text)).join('\n') + '\n';
  }

  private async copyAll(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.exportPlainText());
    } catch {
      // Clipboard API may be unavailable in some restricted WebView policies.
    }
  }

  destroy(): void {
    if (this.repeatTimer !== null) {
      window.clearInterval(this.repeatTimer);
      this.repeatTimer = null;
    }
  }
}
