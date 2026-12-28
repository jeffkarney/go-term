import { type AppState, resolvedThemeIsDark } from '../state';
import type { ChartConfig, ChartLayoutMode, ChartType, DataPoint, ParserFormat } from '../types';
import { formatAxisNumber, formatTimestamp, pointsToCSV, pointsToJSONL } from '../utils/format';

export interface ChartsCallbacks {
  onConfigChange: (cfg: ChartConfig, reparse: boolean) => void;
  onClear: () => void;
  onExportText: (defaultName: string, content: string) => void;
  onExportPNG: (defaultName: string, pngBytes: Uint8Array) => void;
}

const DEFAULT_PALETTE = [
  '#4dabf7', '#51cf66', '#ff922b', '#f06595',
  '#9775fa', '#20c997', '#ffd43b', '#ff6b6b',
  '#66d9e8', '#a9e34b',
];

const DEFAULT_PALETTE_LIGHT = [
  '#0d6efd', '#198754', '#d9480f', '#c2255c',
  '#6741d9', '#099268', '#c68a00', '#c92a2a',
  '#0b7285', '#5c940d',
];

interface SeriesStats {
  count: number;
  last: number;
  min: number;
  max: number;
  avg: number;
  std: number;
}

interface ViewRange {
  xMin: number;
  xMax: number;
}

export class ChartsComponent {
  readonly el: HTMLElement;
  private readonly parserSelect: HTMLSelectElement;
  private readonly customDelimInput: HTMLInputElement;
  private readonly prefixInput: HTMLInputElement;
  private readonly headerCheck: HTMLInputElement;
  private readonly formatBadge: HTMLElement;
  private readonly chartTypeSelect: HTMLSelectElement;
  private readonly layoutSelect: HTMLSelectElement;
  private readonly xAxisSelect: HTMLSelectElement;
  private readonly windowSelect: HTMLSelectElement;
  private readonly pauseBtn: HTMLButtonElement;
  private readonly tableBtn: HTMLButtonElement;
  private readonly gridCheck: HTMLInputElement;
  private readonly pointsCheck: HTMLInputElement;
  private readonly canvasWrap: HTMLElement;
  private readonly canvas: HTMLCanvasElement;
  private readonly emptyEl: HTMLElement;
  private readonly hudEl: HTMLElement;
  private readonly seriesPanel: HTMLElement;
  private readonly tableWrap: HTMLElement;
  private readonly state: AppState;
  private readonly cb: ChartsCallbacks;

  private paused = false;
  private showTable = false;
  private seriesOrder: string[] = [];
  private zoomRange: ViewRange | null = null;
  private draggingPan = false;
  private dragStartX = 0;
  private dragStartRange: ViewRange | null = null;
  private hoverX: number | null = null;
  private hoverY: number | null = null;
  private rafPending = false;
  private resizeObs: ResizeObserver;
  private cachedLastPoints: DataPoint[] = [];
  private cachedSeriesStats = new Map<string, SeriesStats>();
  private lastLegendSignature = '';

  constructor(state: AppState, cb: ChartsCallbacks) {
    this.state = state;
    this.cb = cb;

    this.el = document.createElement('section');
    this.el.className = 'tabpanel split-chart';
    this.el.id = 'panel-charts';
    this.el.setAttribute('role', 'tabpanel');
    this.el.setAttribute('aria-labelledby', 'tab-charts');
    this.el.hidden = true;

    // Controls bar
    const bar = document.createElement('div');
    bar.className = 'panel-bar';

    this.parserSelect = this.makeSelect(
      [
        ['auto', 'Auto Detect'],
        ['csv', 'CSV (,)'],
        ['tsv', 'TSV (Tab)'],
        ['semicolon', 'Semicolon (;)'],
        ['pipe', 'Pipe (|)'],
        ['whitespace', 'Whitespace'],
        ['custom', 'Custom Delim'],
        ['json', 'JSON / NDJSON'],
        ['kv', 'Key=Value'],
      ],
      'Data parser format'
    );
    this.parserSelect.addEventListener('change', () => {
      const fmt = this.parserSelect.value as ParserFormat;
      this.customDelimInput.hidden = fmt !== 'custom';
      this.updateCfg({ parserFormat: fmt }, true);
    });

    this.customDelimInput = document.createElement('input');
    this.customDelimInput.type = 'text';
    this.customDelimInput.className = 'input sm mono';
    this.customDelimInput.style.width = '52px';
    this.customDelimInput.placeholder = '::';
    this.customDelimInput.title = 'Custom delimiter string';
    this.customDelimInput.hidden = true;
    this.customDelimInput.addEventListener('change', () => {
      this.updateCfg({ customDelimiter: this.customDelimInput.value }, true);
    });

    this.prefixInput = document.createElement('input');
    this.prefixInput.type = 'text';
    this.prefixInput.className = 'input sm mono';
    this.prefixInput.style.width = '82px';
    this.prefixInput.placeholder = 'Prefix filter';
    this.prefixInput.title = 'Only parse lines starting with this prefix (optional)';
    this.prefixInput.addEventListener('change', () => {
      this.updateCfg({ linePrefixFilter: this.prefixInput.value }, true);
    });

    const hdrLabel = document.createElement('label');
    hdrLabel.className = 'check-label';
    this.headerCheck = document.createElement('input');
    this.headerCheck.type = 'checkbox';
    this.headerCheck.addEventListener('change', () => {
      this.updateCfg({ hasHeader: this.headerCheck.checked }, true);
    });
    hdrLabel.append(this.headerCheck, document.createTextNode('Header'));

    this.formatBadge = document.createElement('span');
    this.formatBadge.className = 'format-badge';
    this.formatBadge.textContent = 'AUTO';
    this.formatBadge.title = 'Detected stream data format';

    this.chartTypeSelect = this.makeSelect(
      [
        ['line', 'Line'],
        ['area', 'Area'],
        ['scatter', 'Scatter (XY)'],
        ['bar', 'Bar'],
      ],
      'Chart type'
    );
    this.chartTypeSelect.addEventListener('change', () => {
      this.updateCfg({ chartType: this.chartTypeSelect.value as ChartType }, false);
      this.requestDraw();
    });

    this.layoutSelect = this.makeSelect(
      [
        ['overlay', 'Overlay'],
        ['stacked', 'Stacked'],
      ],
      'Plot layout'
    );
    this.layoutSelect.addEventListener('change', () => {
      this.updateCfg({ layoutMode: this.layoutSelect.value as ChartLayoutMode }, false);
      this.requestDraw();
    });

    this.xAxisSelect = this.makeSelect(
      [
        ['', 'X: Sample #'],
        ['__time__', 'X: Time'],
      ],
      'X axis field'
    );
    this.xAxisSelect.addEventListener('change', () => {
      this.zoomRange = null;
      this.updateCfg({ xAxisField: this.xAxisSelect.value }, false);
      this.requestDraw();
    });

    this.windowSelect = this.makeSelect(
      [
        ['100', '100 pts'],
        ['500', '500 pts'],
        ['1000', '1000 pts'],
        ['5000', '5000 pts'],
        ['10000', '10000 pts'],
        ['0', 'All'],
      ],
      'Window size'
    );
    this.windowSelect.addEventListener('change', () => {
      this.zoomRange = null;
      this.updateCfg({ windowSize: parseInt(this.windowSelect.value, 10) }, false);
      this.requestDraw();
    });

    const gridLbl = document.createElement('label');
    gridLbl.className = 'check-label';
    this.gridCheck = document.createElement('input');
    this.gridCheck.type = 'checkbox';
    this.gridCheck.addEventListener('change', () => {
      this.updateCfg({ showGrid: this.gridCheck.checked }, false);
      this.requestDraw();
    });
    gridLbl.append(this.gridCheck, document.createTextNode('Grid'));

    const ptsLbl = document.createElement('label');
    ptsLbl.className = 'check-label';
    this.pointsCheck = document.createElement('input');
    this.pointsCheck.type = 'checkbox';
    this.pointsCheck.addEventListener('change', () => {
      this.updateCfg({ showPoints: this.pointsCheck.checked }, false);
      this.requestDraw();
    });
    ptsLbl.append(this.pointsCheck, document.createTextNode('Pts'));

    const spacer = document.createElement('span');
    spacer.className = 'panel-bar-spacer';

    this.pauseBtn = this.makeBtn('Pause', () => {
      this.paused = !this.paused;
      this.pauseBtn.classList.toggle('active', this.paused);
      this.pauseBtn.textContent = this.paused ? 'Resume' : 'Pause';
      if (!this.paused) this.requestDraw();
    });

    const resetZoomBtn = this.makeBtn('Reset Zoom', () => {
      this.zoomRange = null;
      this.requestDraw();
    });

    this.tableBtn = this.makeBtn('Table', () => {
      this.showTable = !this.showTable;
      this.tableBtn.classList.toggle('active', this.showTable);
      this.tableWrap.hidden = !this.showTable;
      if (this.showTable) this.renderDataTable();
    });

    const expCSV = this.makeBtn('CSV', () => {
      const pts = this.getActivePoints();
      this.cb.onExportText('go-term-data.csv', pointsToCSV(pts, this.seriesOrder));
    });
    const expJSON = this.makeBtn('JSON', () => {
      const pts = this.getActivePoints();
      this.cb.onExportText('go-term-data.jsonl', pointsToJSONL(pts));
    });
    const expPNG = this.makeBtn('PNG', () => this.exportPNG());
    const clearBtn = this.makeBtn('Clear', () => {
      this.seriesOrder = [];
      this.zoomRange = null;
      this.lastLegendSignature = '';
      this.cb.onClear();
      this.requestDraw();
    });

    bar.append(
      this.parserSelect,
      this.customDelimInput,
      this.prefixInput,
      hdrLabel,
      this.formatBadge,
      this.chartTypeSelect,
      this.layoutSelect,
      this.xAxisSelect,
      this.windowSelect,
      gridLbl,
      ptsLbl,
      spacer,
      this.pauseBtn,
      resetZoomBtn,
      this.tableBtn,
      expCSV,
      expJSON,
      expPNG,
      clearBtn
    );

    // Canvas wrap
    this.canvasWrap = document.createElement('div');
    this.canvasWrap.className = 'chart-canvas-wrap';

    this.canvas = document.createElement('canvas');
    this.canvas.className = 'chart-canvas';
    this.canvas.addEventListener('wheel', (e) => this.handleWheel(e), { passive: false });
    this.canvas.addEventListener('mousedown', (e) => this.handleMouseDown(e));
    window.addEventListener('mousemove', (e) => this.handleMouseMove(e));
    window.addEventListener('mouseup', () => {
      this.draggingPan = false;
    });
    this.canvas.addEventListener('mouseleave', () => {
      this.hoverX = null;
      this.hoverY = null;
      this.hudEl.hidden = true;
      this.requestDraw();
    });
    this.canvas.addEventListener('dblclick', () => {
      this.zoomRange = null;
      this.requestDraw();
    });

    this.emptyEl = document.createElement('div');
    this.emptyEl.className = 'chart-empty';
    const emptyTitle = document.createElement('strong');
    emptyTitle.textContent = 'Waiting for structured numeric data…';
    const emptyDesc = document.createElement('span');
    emptyDesc.style.fontSize = '11.5px';
    emptyDesc.textContent = 'Send CSV, TSV, semicolon/pipe/whitespace-delimited, JSON/NDJSON, or key=value lines. Tip: enable Demo Port in the sidebar to test immediately.';
    this.emptyEl.append(emptyTitle, emptyDesc);

    this.hudEl = document.createElement('div');
    this.hudEl.className = 'chart-hud';
    this.hudEl.hidden = true;

    this.canvasWrap.append(this.canvas, this.emptyEl, this.hudEl);

    this.seriesPanel = document.createElement('div');
    this.seriesPanel.className = 'series-panel scroller';

    this.tableWrap = document.createElement('div');
    this.tableWrap.className = 'data-table-wrap scroller';
    this.tableWrap.hidden = true;

    const body = document.createElement('div');
    body.className = 'chart-body';
    body.append(this.canvasWrap, this.seriesPanel, this.tableWrap);

    this.el.append(bar, body);

    this.resizeObs = new ResizeObserver(() => this.requestDraw());
    this.resizeObs.observe(this.canvasWrap);
  }

  private makeSelect(items: Array<[string, string]>, ariaLabel: string): HTMLSelectElement {
    const s = document.createElement('select');
    s.className = 'select sm';
    s.setAttribute('aria-label', ariaLabel);
    for (const [val, lbl] of items) {
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = lbl;
      s.append(opt);
    }
    return s;
  }

  private makeBtn(label: string, onClick: () => void): HTMLButtonElement {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn sm';
    b.textContent = label;
    b.addEventListener('click', onClick);
    return b;
  }

  private currentCfg(): ChartConfig | null {
    const port = this.state.selectedPort;
    if (!port) return null;
    return this.state.getProfile(port.key).chart;
  }

  private updateCfg(patch: Partial<ChartConfig>, reparse: boolean): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    this.cb.onConfigChange({ ...cfg, ...patch }, reparse);
  }

  private getActivePoints(): DataPoint[] {
    const port = this.state.selectedPort;
    if (!port) return [];
    const buf = this.state.getBuffer(port.key);
    const cfg = this.state.getProfile(port.key).chart;
    const all = buf.points;
    if (cfg.windowSize > 0 && all.length > cfg.windowSize) {
      return all.slice(-cfg.windowSize);
    }
    return all;
  }

  syncControls(): void {
    const cfg = this.currentCfg();
    if (!cfg) return;
    this.parserSelect.value = cfg.parserFormat;
    this.customDelimInput.hidden = cfg.parserFormat !== 'custom';
    this.customDelimInput.value = cfg.customDelimiter;
    this.prefixInput.value = cfg.linePrefixFilter;
    this.headerCheck.checked = cfg.hasHeader;
    this.chartTypeSelect.value = cfg.chartType;
    this.layoutSelect.value = cfg.layoutMode;
    this.windowSelect.value = String(cfg.windowSize);
    this.gridCheck.checked = cfg.showGrid;
    this.pointsCheck.checked = cfg.showPoints;
    this.updateXAxisOptions(cfg.xAxisField);
  }

  rebuildFromState(): void {
    this.syncControls();
    this.seriesOrder = [];
    this.zoomRange = null;
    this.lastLegendSignature = '';
    this.requestDraw();
  }

  notifyNewData(): void {
    if (this.el.hidden || this.paused) return;
    this.requestDraw();
  }

  requestDraw(): void {
    if (this.rafPending || this.el.hidden) return;
    this.rafPending = true;
    requestAnimationFrame(() => {
      this.rafPending = false;
      this.draw();
    });
  }

  private seriesColor(name: string, idx: number, cfg: ChartConfig): string {
    if (cfg.seriesColors[name]) return cfg.seriesColors[name];
    const palette = resolvedThemeIsDark(this.state.settings.ui.theme)
      ? DEFAULT_PALETTE
      : DEFAULT_PALETTE_LIGHT;
    return palette[idx % palette.length];
  }

  private updateSeriesOrder(points: DataPoint[]): void {
    const seen = new Set(this.seriesOrder);
    let changed = false;
    for (const pt of points) {
      const keys = pt.order?.length ? pt.order : Object.keys(pt.values);
      for (const k of keys) {
        if (!seen.has(k)) {
          seen.add(k);
          this.seriesOrder.push(k);
          changed = true;
        }
      }
    }
    if (changed) {
      const cfg = this.currentCfg();
      this.updateXAxisOptions(cfg?.xAxisField ?? '');
    }
  }

  private updateXAxisOptions(selected: string): void {
    const existing = Array.from(this.xAxisSelect.options).map((o) => o.value).join('|');
    const desired = ['', '__time__', ...this.seriesOrder].join('|');
    if (existing !== desired) {
      this.xAxisSelect.textContent = '';
      for (const [val, lbl] of [
        ['', 'X: Sample #'],
        ['__time__', 'X: Time'],
        ...this.seriesOrder.map((s): [string, string] => [s, `X: ${s}`]),
      ]) {
        const opt = document.createElement('option');
        opt.value = val;
        opt.textContent = lbl;
        this.xAxisSelect.append(opt);
      }
    }
    this.xAxisSelect.value = selected;
  }

  private xValueOf(pt: DataPoint, xField: string): number {
    if (xField === '__time__') return pt.timestampMs;
    if (xField && xField in pt.values) return pt.values[xField];
    return pt.index;
  }

  private draw(): void {
    const port = this.state.selectedPort;
    const cfg = this.currentCfg();
    if (!port || !cfg) return;

    const rect = this.canvasWrap.getBoundingClientRect();
    const w = Math.floor(rect.width);
    const h = Math.floor(rect.height);
    if (w <= 20 || h <= 20) return;

    const dpr = window.devicePixelRatio || 1;
    if (this.canvas.width !== Math.floor(w * dpr) || this.canvas.height !== Math.floor(h * dpr)) {
      this.canvas.width = Math.floor(w * dpr);
      this.canvas.height = Math.floor(h * dpr);
    }

    const ctx = this.canvas.getContext('2d');
    if (!ctx) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

    const isDark = resolvedThemeIsDark(this.state.settings.ui.theme);
    const bgColor = isDark ? '#0b0e13' : '#ffffff';
    const gridColor = isDark ? 'rgba(148,163,184,0.14)' : 'rgba(71,85,105,0.14)';
    const axisText = isDark ? '#93a2b7' : '#526071';
    const crosshairColor = isDark ? 'rgba(226,232,240,0.35)' : 'rgba(15,23,42,0.30)';

    ctx.fillStyle = bgColor;
    ctx.fillRect(0, 0, w, h);

    const buf = this.state.getBuffer(port.key);
    const pts = this.getActivePoints();
    this.cachedLastPoints = pts;
    this.updateSeriesOrder(pts);

    this.formatBadge.textContent = (buf.detectedFormat || cfg.parserFormat || 'auto').toUpperCase();

    if (pts.length === 0) {
      this.emptyEl.hidden = false;
      this.hudEl.hidden = true;
      this.renderLegendAndStats([], cfg);
      if (this.showTable) this.renderDataTable();
      return;
    }
    this.emptyEl.hidden = true;

    const hiddenSet = new Set(cfg.hiddenSeries);
    const visibleSeries = this.seriesOrder.filter((s) => !hiddenSet.has(s) && s !== cfg.xAxisField);

    // Compute stats across active window
    this.cachedSeriesStats.clear();
    for (const s of this.seriesOrder) {
      let count = 0;
      let sum = 0;
      let min = Infinity;
      let max = -Infinity;
      let last = 0;
      for (const pt of pts) {
        if (!(s in pt.values)) continue;
        const v = pt.values[s];
        count++;
        sum += v;
        last = v;
        if (v < min) min = v;
        if (v > max) max = v;
      }
      if (count > 0) {
        const avg = sum / count;
        let sq = 0;
        for (const pt of pts) {
          if (!(s in pt.values)) continue;
          const d = pt.values[s] - avg;
          sq += d * d;
        }
        this.cachedSeriesStats.set(s, { count, last, min, max, avg, std: Math.sqrt(sq / count) });
      }
    }

    // X bounds
    let xMin = Infinity;
    let xMax = -Infinity;
    for (const pt of pts) {
      const xv = this.xValueOf(pt, cfg.xAxisField);
      if (xv < xMin) xMin = xv;
      if (xv > xMax) xMax = xv;
    }
    if (this.zoomRange) {
      xMin = this.zoomRange.xMin;
      xMax = this.zoomRange.xMax;
    }
    if (!Number.isFinite(xMin) || !Number.isFinite(xMax)) return;
    if (xMax === xMin) {
      xMin -= 0.5;
      xMax += 0.5;
    }

    const padL = 68;
    const padR = 14;
    const padT = 12;
    const padB = 26;
    const plotW = Math.max(10, w - padL - padR);
    const totalPlotH = Math.max(10, h - padT - padB);

    const mapX = (x: number) => padL + ((x - xMin) / (xMax - xMin)) * plotW;

    const drawBand = (
      seriesList: string[],
      bandTop: number,
      bandH: number,
      showXLabels: boolean
    ) => {
      let yMin = Infinity;
      let yMax = -Infinity;
      for (const pt of pts) {
        const xv = this.xValueOf(pt, cfg.xAxisField);
        if (xv < xMin || xv > xMax) continue;
        for (const s of seriesList) {
          if (!(s in pt.values)) continue;
          const yv = pt.values[s];
          if (yv < yMin) yMin = yv;
          if (yv > yMax) yMax = yv;
        }
      }
      if (!Number.isFinite(yMin) || !Number.isFinite(yMax)) {
        yMin = 0;
        yMax = 1;
      }
      if (yMax === yMin) {
        const pad = Math.abs(yMin) * 0.1 || 1;
        yMin -= pad;
        yMax += pad;
      } else {
        const pad = (yMax - yMin) * 0.08;
        yMin -= pad;
        yMax += pad;
      }

      const mapY = (y: number) => bandTop + bandH - ((y - yMin) / (yMax - yMin)) * bandH;

      // Grid & Y labels
      ctx.font = '10.5px ui-monospace, Menlo, Consolas, monospace';
      ctx.textBaseline = 'middle';
      ctx.textAlign = 'right';
      const yTicks = Math.max(2, Math.min(6, Math.floor(bandH / 34)));
      for (let i = 0; i <= yTicks; i++) {
        const frac = i / yTicks;
        const val = yMin + (yMax - yMin) * frac;
        const py = bandTop + bandH - frac * bandH;
        if (cfg.showGrid) {
          ctx.strokeStyle = gridColor;
          ctx.lineWidth = 1;
          ctx.beginPath();
          ctx.moveTo(padL, py);
          ctx.lineTo(padL + plotW, py);
          ctx.stroke();
        }
        ctx.fillStyle = axisText;
        ctx.fillText(formatAxisNumber(val), padL - 6, py);
      }

      // Vertical grid + X labels
      if (showXLabels) {
        const xTicks = Math.max(2, Math.min(8, Math.floor(plotW / 105)));
        ctx.textAlign = 'center';
        ctx.textBaseline = 'top';
        for (let i = 0; i <= xTicks; i++) {
          const frac = i / xTicks;
          const xv = xMin + (xMax - xMin) * frac;
          const px = padL + frac * plotW;
          if (cfg.showGrid) {
            ctx.strokeStyle = gridColor;
            ctx.beginPath();
            ctx.moveTo(px, padT);
            ctx.lineTo(px, padT + totalPlotH);
            ctx.stroke();
          }
          ctx.fillStyle = axisText;
          const lbl = cfg.xAxisField === '__time__'
            ? formatTimestamp(xv)
            : formatAxisNumber(xv);
          ctx.fillText(lbl, px, padT + totalPlotH + 6);
        }
      }

      // Border around band
      ctx.strokeStyle = gridColor;
      ctx.strokeRect(padL, bandTop, plotW, bandH);

      // Clip to plot area
      ctx.save();
      ctx.beginPath();
      ctx.rect(padL, bandTop, plotW, bandH);
      ctx.clip();

      for (const s of seriesList) {
        const sIdx = this.seriesOrder.indexOf(s);
        const color = this.seriesColor(s, sIdx, cfg);
        const rawXY: Array<[number, number]> = [];
        for (const pt of pts) {
          if (!(s in pt.values)) continue;
          const xv = this.xValueOf(pt, cfg.xAxisField);
          if (xv < xMin || xv > xMax) continue;
          rawXY.push([mapX(xv), mapY(pt.values[s])]);
        }
        if (rawXY.length === 0) continue;

        if (cfg.chartType === 'bar') {
          const bw = Math.max(1.5, Math.min(18, (plotW / Math.max(1, rawXY.length)) * 0.72));
          const basePy = Math.min(bandTop + bandH, Math.max(bandTop, mapY(0)));
          ctx.fillStyle = color;
          ctx.globalAlpha = 0.78;
          for (const [px, py] of rawXY) {
            const top = Math.min(py, basePy);
            ctx.fillRect(px - bw / 2, top, bw, Math.max(1, Math.abs(basePy - py)));
          }
          ctx.globalAlpha = 1;
          continue;
        }

        if (cfg.chartType === 'scatter') {
          ctx.fillStyle = color;
          for (const [px, py] of rawXY) {
            ctx.beginPath();
            ctx.arc(px, py, 2.5, 0, Math.PI * 2);
            ctx.fill();
          }
          continue;
        }

        // Min/max bucket decimation when dense (preserves spikes at 60fps).
        const drawPts = rawXY.length > plotW * 2 ? decimateMinMax(rawXY, Math.floor(plotW)) : rawXY;

        if (cfg.chartType === 'area') {
          const basePy = Math.min(bandTop + bandH, Math.max(bandTop, mapY(0)));
          ctx.beginPath();
          ctx.moveTo(drawPts[0][0], basePy);
          for (const [px, py] of drawPts) ctx.lineTo(px, py);
          ctx.lineTo(drawPts[drawPts.length - 1][0], basePy);
          ctx.closePath();
          ctx.fillStyle = color;
          ctx.globalAlpha = 0.16;
          ctx.fill();
          ctx.globalAlpha = 1;
        }

        ctx.strokeStyle = color;
        ctx.lineWidth = 1.6;
        ctx.lineJoin = 'round';
        ctx.beginPath();
        ctx.moveTo(drawPts[0][0], drawPts[0][1]);
        for (let i = 1; i < drawPts.length; i++) {
          ctx.lineTo(drawPts[i][0], drawPts[i][1]);
        }
        ctx.stroke();

        if (cfg.showPoints && rawXY.length <= 800) {
          ctx.fillStyle = color;
          for (const [px, py] of rawXY) {
            ctx.beginPath();
            ctx.arc(px, py, 2.3, 0, Math.PI * 2);
            ctx.fill();
          }
        }
      }

      // Label inside stacked band
      if (seriesList.length === 1 && cfg.layoutMode === 'stacked') {
        ctx.fillStyle = this.seriesColor(seriesList[0], this.seriesOrder.indexOf(seriesList[0]), cfg);
        ctx.font = 'bold 11px ui-monospace, Menlo, Consolas, monospace';
        ctx.textAlign = 'left';
        ctx.textBaseline = 'top';
        ctx.fillText(seriesList[0], padL + 8, bandTop + 5);
      }

      ctx.restore();
    };

    if (visibleSeries.length > 0) {
      if (cfg.layoutMode === 'stacked') {
        const gap = 8;
        const bandH = Math.max(24, (totalPlotH - gap * (visibleSeries.length - 1)) / visibleSeries.length);
        visibleSeries.forEach((s, i) => {
          const top = padT + i * (bandH + gap);
          drawBand([s], top, bandH, i === visibleSeries.length - 1);
        });
      } else {
        drawBand(visibleSeries, padT, totalPlotH, true);
      }
    }

    // Hover crosshair & HUD
    if (this.hoverX !== null && this.hoverX >= padL && this.hoverX <= padL + plotW) {
      const targetX = xMin + ((this.hoverX - padL) / plotW) * (xMax - xMin);
      let nearest: DataPoint | null = null;
      let bestDist = Infinity;
      for (const pt of pts) {
        const d = Math.abs(this.xValueOf(pt, cfg.xAxisField) - targetX);
        if (d < bestDist) {
          bestDist = d;
          nearest = pt;
        }
      }
      if (nearest) {
        const cx = mapX(this.xValueOf(nearest, cfg.xAxisField));
        ctx.strokeStyle = crosshairColor;
        ctx.setLineDash([4, 3]);
        ctx.lineWidth = 1;
        ctx.beginPath();
        ctx.moveTo(cx, padT);
        ctx.lineTo(cx, padT + totalPlotH);
        if (this.hoverY !== null && this.hoverY >= padT && this.hoverY <= padT + totalPlotH) {
          ctx.moveTo(padL, this.hoverY);
          ctx.lineTo(padL + plotW, this.hoverY);
        }
        ctx.stroke();
        ctx.setLineDash([]);

        this.hudEl.hidden = false;
        this.hudEl.textContent = '';
        const hdr = document.createElement('div');
        hdr.style.fontWeight = '700';
        hdr.textContent = cfg.xAxisField === '__time__'
          ? formatTimestamp(nearest.timestampMs)
          : `#${nearest.index} (${formatTimestamp(nearest.timestampMs)})`;
        this.hudEl.append(hdr);
        for (const s of visibleSeries.slice(0, 10)) {
          if (!(s in nearest.values)) continue;
          const row = document.createElement('div');
          row.style.color = this.seriesColor(s, this.seriesOrder.indexOf(s), cfg);
          row.textContent = `${s}: ${formatAxisNumber(nearest.values[s])}`;
          this.hudEl.append(row);
        }
      }
    } else {
      this.hudEl.hidden = true;
    }

    this.renderLegendAndStats(visibleSeries, cfg);
    if (this.showTable) this.renderDataTable();
  }

  private renderLegendAndStats(_visibleSeries: string[], cfg: ChartConfig): void {
    const sig = this.seriesOrder
      .map((s) => {
        const st = this.cachedSeriesStats.get(s);
        return `${s}:${cfg.hiddenSeries.includes(s)}:${cfg.seriesColors[s] ?? ''}:${st ? st.last.toFixed(4) + ':' + st.count : ''}`;
      })
      .join('|');
    if (sig === this.lastLegendSignature) return;
    this.lastLegendSignature = sig;

    this.seriesPanel.textContent = '';
    if (this.seriesOrder.length === 0) return;

    this.seriesOrder.forEach((s, idx) => {
      const hidden = cfg.hiddenSeries.includes(s);
      const card = document.createElement('div');
      card.className = hidden ? 'series-card hidden-series' : 'series-card';

      const colorInput = document.createElement('input');
      colorInput.type = 'color';
      colorInput.className = 'series-color-input';
      colorInput.value = this.seriesColor(s, idx, cfg);
      colorInput.title = `Change color for ${s}`;
      colorInput.addEventListener('input', () => {
        const cur = this.currentCfg();
        if (!cur) return;
        this.updateCfg({ seriesColors: { ...cur.seriesColors, [s]: colorInput.value } }, false);
        this.lastLegendSignature = '';
        this.requestDraw();
      });

      const nameBtn = document.createElement('button');
      nameBtn.type = 'button';
      nameBtn.className = 'series-name-btn';
      nameBtn.textContent = s;
      nameBtn.title = hidden ? `Show ${s}` : `Hide ${s}`;
      nameBtn.addEventListener('click', () => {
        const cur = this.currentCfg();
        if (!cur) return;
        const nextHidden = cur.hiddenSeries.includes(s)
          ? cur.hiddenSeries.filter((x) => x !== s)
          : [...cur.hiddenSeries, s];
        this.updateCfg({ hiddenSeries: nextHidden }, false);
        this.lastLegendSignature = '';
        this.requestDraw();
      });

      const st = this.cachedSeriesStats.get(s);
      const statsEl = document.createElement('span');
      statsEl.className = 'series-stats';
      if (st) {
        statsEl.textContent = `last=${formatAxisNumber(st.last)} min=${formatAxisNumber(st.min)} max=${formatAxisNumber(st.max)} avg=${formatAxisNumber(st.avg)} σ=${formatAxisNumber(st.std)}`;
      }

      card.append(colorInput, nameBtn, statsEl);
      this.seriesPanel.append(card);
    });
  }

  private renderDataTable(): void {
    const pts = this.cachedLastPoints.slice(-50).reverse();
    this.tableWrap.textContent = '';
    if (pts.length === 0) return;

    const tbl = document.createElement('table');
    tbl.className = 'data-table';
    const thead = document.createElement('thead');
    const hrow = document.createElement('tr');
    for (const h of ['#', 'Time', ...this.seriesOrder]) {
      const th = document.createElement('th');
      th.textContent = h;
      hrow.append(th);
    }
    thead.append(hrow);
    const tbody = document.createElement('tbody');
    for (const pt of pts) {
      const tr = document.createElement('tr');
      const tdIdx = document.createElement('td');
      tdIdx.textContent = String(pt.index);
      const tdTs = document.createElement('td');
      tdTs.textContent = formatTimestamp(pt.timestampMs);
      tr.append(tdIdx, tdTs);
      for (const s of this.seriesOrder) {
        const td = document.createElement('td');
        td.textContent = s in pt.values ? formatAxisNumber(pt.values[s]) : '';
        tr.append(td);
      }
      tbody.append(tr);
    }
    tbl.append(thead, tbody);
    this.tableWrap.append(tbl);
  }

  private getCurrentXBounds(): ViewRange | null {
    const pts = this.cachedLastPoints;
    const cfg = this.currentCfg();
    if (!cfg || pts.length === 0) return null;
    if (this.zoomRange) return { ...this.zoomRange };
    let xMin = Infinity;
    let xMax = -Infinity;
    for (const pt of pts) {
      const xv = this.xValueOf(pt, cfg.xAxisField);
      if (xv < xMin) xMin = xv;
      if (xv > xMax) xMax = xv;
    }
    if (!Number.isFinite(xMin) || !Number.isFinite(xMax)) return null;
    if (xMax === xMin) return { xMin: xMin - 0.5, xMax: xMax + 0.5 };
    return { xMin, xMax };
  }

  private handleWheel(e: WheelEvent): void {
    const bounds = this.getCurrentXBounds();
    if (!bounds) return;
    e.preventDefault();
    const rect = this.canvas.getBoundingClientRect();
    const plotW = Math.max(10, rect.width - 68 - 14);
    const frac = Math.max(0, Math.min(1, (e.clientX - rect.left - 68) / plotW));
    const span = bounds.xMax - bounds.xMin;
    const factor = e.deltaY > 0 ? 1.2 : 1 / 1.2;
    const anchor = bounds.xMin + span * frac;
    const nextSpan = Math.max(1e-6, span * factor);
    this.zoomRange = {
      xMin: anchor - nextSpan * frac,
      xMax: anchor + nextSpan * (1 - frac),
    };
    this.requestDraw();
  }

  private handleMouseDown(e: MouseEvent): void {
    if (e.button !== 0) return;
    const bounds = this.getCurrentXBounds();
    if (!bounds) return;
    this.draggingPan = true;
    this.dragStartX = e.clientX;
    this.dragStartRange = bounds;
  }

  private handleMouseMove(e: MouseEvent): void {
    const rect = this.canvas.getBoundingClientRect();
    if (this.draggingPan && this.dragStartRange) {
      const plotW = Math.max(10, rect.width - 68 - 14);
      const dx = e.clientX - this.dragStartX;
      const span = this.dragStartRange.xMax - this.dragStartRange.xMin;
      const shift = -(dx / plotW) * span;
      this.zoomRange = {
        xMin: this.dragStartRange.xMin + shift,
        xMax: this.dragStartRange.xMax + shift,
      };
      this.requestDraw();
      return;
    }
    if (
      e.clientX >= rect.left &&
      e.clientX <= rect.right &&
      e.clientY >= rect.top &&
      e.clientY <= rect.bottom
    ) {
      this.hoverX = e.clientX - rect.left;
      this.hoverY = e.clientY - rect.top;
      this.requestDraw();
    }
  }

  private exportPNG(): void {
    this.canvas.toBlob((blob) => {
      if (!blob) return;
      void blob.arrayBuffer().then((buf) => {
        this.cb.onExportPNG('go-term-chart.png', new Uint8Array(buf));
      });
    }, 'image/png');
  }

  destroy(): void {
    this.resizeObs.disconnect();
  }
}

function decimateMinMax(pts: Array<[number, number]>, buckets: number): Array<[number, number]> {
  if (buckets <= 0 || pts.length <= buckets * 2) return pts;
  const out: Array<[number, number]> = [];
  const step = pts.length / buckets;
  for (let b = 0; b < buckets; b++) {
    const start = Math.floor(b * step);
    const end = Math.min(pts.length, Math.floor((b + 1) * step));
    if (end <= start) continue;
    let minPt = pts[start];
    let maxPt = pts[start];
    for (let i = start + 1; i < end; i++) {
      if (pts[i][1] < minPt[1]) minPt = pts[i];
      if (pts[i][1] > maxPt[1]) maxPt = pts[i];
    }
    if (minPt[0] <= maxPt[0]) {
      out.push(minPt);
      if (maxPt !== minPt) out.push(maxPt);
    } else {
      out.push(maxPt);
      if (maxPt !== minPt) out.push(minPt);
    }
  }
  return out;
}
