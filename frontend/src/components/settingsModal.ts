import type { AppState } from '../state';
import type { FlowControlMode, LineEndingMode, ParityMode, ParserFormat, StopBitsMode, ThemeMode } from '../types';

export interface SettingsModalCallbacks {
  onThemeChange: (theme: ThemeMode) => void;
  onDefaultsChange: () => void;
  onResetAll: () => void;
}

export class SettingsModalComponent {
  readonly el: HTMLDialogElement;
  private readonly themeSelect: HTMLSelectElement;
  private readonly baudInput: HTMLInputElement;
  private readonly dataBitsSelect: HTMLSelectElement;
  private readonly paritySelect: HTMLSelectElement;
  private readonly stopSelect: HTMLSelectElement;
  private readonly flowSelect: HTMLSelectElement;
  private readonly lineEndSelect: HTMLSelectElement;
  private readonly parserSelect: HTMLSelectElement;
  private readonly configPathEl: HTMLElement;
  private readonly state: AppState;
  private readonly cb: SettingsModalCallbacks;

  constructor(state: AppState, cb: SettingsModalCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('dialog');
    this.el.className = 'modal';
    this.el.setAttribute('aria-labelledby', 'settings-modal-title');
    this.el.setAttribute('closedby', 'any');

    // Reset returnValue on close per native <dialog> best practices.
    this.el.addEventListener('close', () => {
      this.el.returnValue = '';
    });

    // Pointer-outside light-dismiss fallback for engines without closedby.
    if (!('closedBy' in HTMLDialogElement.prototype)) {
      let pressedOutside = false;
      const outside = (e: PointerEvent) => {
        const r = this.el.getBoundingClientRect();
        return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
      };
      this.el.addEventListener('pointerdown', (e) => {
        pressedOutside = outside(e);
      });
      this.el.addEventListener('pointerup', (e) => {
        if (pressedOutside && outside(e)) this.el.close();
      });
    }

    const header = document.createElement('div');
    header.className = 'modal-header';
    const title = document.createElement('h1');
    title.id = 'settings-modal-title';
    title.textContent = 'Settings';
    const closeTop = document.createElement('button');
    closeTop.type = 'button';
    closeTop.className = 'btn sm';
    closeTop.textContent = 'Close';
    closeTop.setAttribute('aria-label', 'Close settings');
    closeTop.addEventListener('click', () => this.el.close());
    header.append(title, closeTop);

    const body = document.createElement('div');
    body.className = 'modal-body scroller';

    // Appearance section
    const appearance = this.makeSection('Appearance');
    const themeField = this.makeField('Color theme');
    this.themeSelect = document.createElement('select');
    this.themeSelect.className = 'select';
    this.themeSelect.autofocus = true;
    for (const [val, lbl] of [
      ['system', 'System'],
      ['dark', 'Dark'],
      ['light', 'Light'],
    ]) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = lbl;
      this.themeSelect.append(opt);
    }
    this.themeSelect.addEventListener('change', () => {
      this.cb.onThemeChange(this.themeSelect.value as ThemeMode);
    });
    themeField.append(this.themeSelect);
    appearance.append(themeField);

    // Defaults section
    const defs = this.makeSection('Defaults for New Ports');
    const grid = document.createElement('div');
    grid.className = 'modal-grid';

    const baudF = this.makeField('Baud Rate');
    this.baudInput = document.createElement('input');
    this.baudInput.type = 'number';
    this.baudInput.className = 'input mono';
    this.baudInput.min = '50';
    this.baudInput.addEventListener('change', () => {
      const v = parseInt(this.baudInput.value, 10);
      if (Number.isFinite(v) && v >= 50) {
        this.state.settings.defaults.serial.baudRate = v;
        this.cb.onDefaultsChange();
      }
    });
    baudF.append(this.baudInput);

    const dataF = this.makeField('Data Bits');
    this.dataBitsSelect = this.makeSimpleSelect(['5', '6', '7', '8']);
    this.dataBitsSelect.addEventListener('change', () => {
      this.state.settings.defaults.serial.dataBits = parseInt(this.dataBitsSelect.value, 10);
      this.cb.onDefaultsChange();
    });
    dataF.append(this.dataBitsSelect);

    const parF = this.makeField('Parity');
    this.paritySelect = this.makeSimpleSelect([
      ['none', 'None'], ['odd', 'Odd'], ['even', 'Even'], ['mark', 'Mark'], ['space', 'Space'],
    ]);
    this.paritySelect.addEventListener('change', () => {
      this.state.settings.defaults.serial.parity = this.paritySelect.value as ParityMode;
      this.cb.onDefaultsChange();
    });
    parF.append(this.paritySelect);

    const stopF = this.makeField('Stop Bits');
    this.stopSelect = this.makeSimpleSelect(['1', '1.5', '2']);
    this.stopSelect.addEventListener('change', () => {
      this.state.settings.defaults.serial.stopBits = this.stopSelect.value as StopBitsMode;
      this.cb.onDefaultsChange();
    });
    stopF.append(this.stopSelect);

    const flowF = this.makeField('Flow Control');
    this.flowSelect = this.makeSimpleSelect([
      ['none', 'None'], ['rtscts', 'RTS/CTS'], ['xonxoff', 'XON/XOFF'],
    ]);
    this.flowSelect.addEventListener('change', () => {
      this.state.settings.defaults.serial.flowControl = this.flowSelect.value as FlowControlMode;
      this.cb.onDefaultsChange();
    });
    flowF.append(this.flowSelect);

    const leF = this.makeField('Line Ending');
    this.lineEndSelect = this.makeSimpleSelect([
      ['lf', 'LF (\\n)'], ['crlf', 'CRLF (\\r\\n)'], ['cr', 'CR (\\r)'], ['none', 'None'],
    ]);
    this.lineEndSelect.addEventListener('change', () => {
      this.state.settings.defaults.terminal.lineEnding = this.lineEndSelect.value as LineEndingMode;
      this.cb.onDefaultsChange();
    });
    leF.append(this.lineEndSelect);

    const pF = this.makeField('Chart Parser');
    this.parserSelect = this.makeSimpleSelect([
      ['auto', 'Auto Detect'], ['csv', 'CSV'], ['tsv', 'TSV'], ['semicolon', 'Semicolon'],
      ['pipe', 'Pipe'], ['whitespace', 'Whitespace'], ['custom', 'Custom'],
      ['json', 'JSON / NDJSON'], ['kv', 'Key=Value'],
    ]);
    this.parserSelect.addEventListener('change', () => {
      this.state.settings.defaults.chart.parserFormat = this.parserSelect.value as ParserFormat;
      this.cb.onDefaultsChange();
    });
    pF.append(this.parserSelect);

    grid.append(baudF, dataF, parF, stopF, flowF, leF, pF);
    defs.append(grid);

    // Shortcuts section
    const shortcuts = this.makeSection('Keyboard Shortcuts');
    const scList = document.createElement('div');
    scList.className = 'shortcut-list';
    for (const [k, desc] of [
      ['Ctrl+Shift+C', 'Connect / Disconnect selected port'],
      ['Ctrl+F', 'Search terminal output'],
      ['Ctrl+L', 'Clear active terminal / chart view'],
      ['Ctrl+1 / 2 / 3 / 4', 'Switch to Terminal / Binary / Charts / Firmware'],
      ['Up / Down', 'Navigate terminal command history'],
    ]) {
      const kbd = document.createElement('kbd');
      kbd.textContent = k;
      const span = document.createElement('span');
      span.textContent = desc;
      scList.append(kbd, span);
    }
    shortcuts.append(scList);

    // Config path section
    const storage = this.makeSection('Configuration Storage');
    this.configPathEl = document.createElement('code');
    this.configPathEl.style.fontFamily = 'var(--font-mono)';
    this.configPathEl.style.fontSize = '11px';
    this.configPathEl.style.color = 'var(--text-muted)';
    this.configPathEl.style.wordBreak = 'break-all';
    storage.append(this.configPathEl);

    body.append(appearance, defs, shortcuts, storage);

    const footer = document.createElement('div');
    footer.className = 'modal-footer';

    const resetWrap = document.createElement('div');
    resetWrap.style.display = 'inline-flex';
    resetWrap.style.alignItems = 'center';
    resetWrap.style.gap = '6px';

    const resetBtn = document.createElement('button');
    resetBtn.type = 'button';
    resetBtn.className = 'btn danger';
    resetBtn.textContent = 'Reset All Settings';

    const confirmWrap = document.createElement('span');
    confirmWrap.style.display = 'inline-flex';
    confirmWrap.style.alignItems = 'center';
    confirmWrap.style.gap = '6px';
    confirmWrap.style.visibility = 'hidden';

    const confirmResetBtn = document.createElement('button');
    confirmResetBtn.type = 'button';
    confirmResetBtn.className = 'btn danger';
    confirmResetBtn.textContent = 'Confirm Reset';
    confirmResetBtn.addEventListener('click', () => {
      confirmWrap.style.visibility = 'hidden';
      resetBtn.disabled = false;
      this.cb.onResetAll();
      this.el.close();
    });

    const cancelResetBtn = document.createElement('button');
    cancelResetBtn.type = 'button';
    cancelResetBtn.className = 'btn';
    cancelResetBtn.textContent = 'Cancel';
    cancelResetBtn.addEventListener('click', () => {
      confirmWrap.style.visibility = 'hidden';
      resetBtn.disabled = false;
    });

    resetBtn.addEventListener('click', () => {
      resetBtn.disabled = true;
      confirmWrap.style.visibility = 'visible';
      cancelResetBtn.focus();
    });

    this.el.addEventListener('close', () => {
      confirmWrap.style.visibility = 'hidden';
      resetBtn.disabled = false;
    });

    confirmWrap.append(confirmResetBtn, cancelResetBtn);
    resetWrap.append(resetBtn, confirmWrap);

    const form = document.createElement('form');
    form.method = 'dialog';
    const doneBtn = document.createElement('button');
    doneBtn.className = 'btn primary';
    doneBtn.value = 'done';
    doneBtn.textContent = 'Done';
    form.append(doneBtn);

    footer.append(resetWrap, form);
    this.el.append(header, body, footer);
  }

  private makeSection(heading: string): HTMLElement {
    const sec = document.createElement('div');
    sec.className = 'modal-section';
    const h2 = document.createElement('h2');
    h2.textContent = heading;
    sec.append(h2);
    return sec;
  }

  private makeField(label: string): HTMLElement {
    const div = document.createElement('div');
    div.className = 'modal-field';
    const lbl = document.createElement('label');
    lbl.textContent = label;
    div.append(lbl);
    return div;
  }

  private makeSimpleSelect(items: Array<string | [string, string]>): HTMLSelectElement {
    const s = document.createElement('select');
    s.className = 'select';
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

  open(): void {
    const isDarkNow = window.matchMedia('(prefers-color-scheme: dark)').matches;
    this.themeSelect.options[0].textContent = `System (Currently ${isDarkNow ? 'Dark' : 'Light'})`;
    this.themeSelect.value = this.state.settings.ui.theme;

    const d = this.state.settings.defaults;
    this.baudInput.value = String(d.serial.baudRate);
    this.dataBitsSelect.value = String(d.serial.dataBits);
    this.paritySelect.value = d.serial.parity;
    this.stopSelect.value = d.serial.stopBits;
    this.flowSelect.value = d.serial.flowControl;
    this.lineEndSelect.value = d.terminal.lineEnding;
    this.parserSelect.value = d.chart.parserFormat;
    this.configPathEl.textContent = this.state.configPath;

    this.el.showModal();
  }
}
