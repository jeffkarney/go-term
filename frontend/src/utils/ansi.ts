export interface AnsiStyle {
  fg: string | null;
  bg: string | null;
  bold: boolean;
  dim: boolean;
  italic: boolean;
  underline: boolean;
  inverse: boolean;
}

export interface AnsiSpan {
  text: string;
  style: AnsiStyle;
}

export function defaultAnsiStyle(): AnsiStyle {
  return {
    fg: null,
    bg: null,
    bold: false,
    dim: false,
    italic: false,
    underline: false,
    inverse: false,
  };
}

function cloneStyle(s: AnsiStyle): AnsiStyle {
  return { ...s };
}

const STANDARD_COLORS = [
  '#282c34', '#e05252', '#49b675', '#d9a441',
  '#4f9cf9', '#c678dd', '#38b2ac', '#cfd4dc',
];

const BRIGHT_COLORS = [
  '#636d83', '#ff6b6b', '#69db7c', '#ffd43b',
  '#74c0fc', '#e599f7', '#66d9e8', '#f1f5f9',
];

function color256(idx: number): string {
  if (idx < 0 || idx > 255) return '#cfd4dc';
  if (idx < 8) return STANDARD_COLORS[idx];
  if (idx < 16) return BRIGHT_COLORS[idx - 8];
  if (idx >= 232) {
    const g = 8 + (idx - 232) * 10;
    return `rgb(${g}, ${g}, ${g})`;
  }
  const n = idx - 16;
  const r = Math.floor(n / 36);
  const g = Math.floor((n % 36) / 6);
  const b = n % 6;
  const toVal = (c: number) => (c === 0 ? 0 : 55 + c * 40);
  return `rgb(${toVal(r)}, ${toVal(g)}, ${toVal(b)})`;
}

export function applySGR(codes: number[], style: AnsiStyle): void {
  if (codes.length === 0) {
    Object.assign(style, defaultAnsiStyle());
    return;
  }
  for (let i = 0; i < codes.length; i++) {
    const code = codes[i];
    if (code === 0) {
      Object.assign(style, defaultAnsiStyle());
    } else if (code === 1) {
      style.bold = true;
    } else if (code === 2) {
      style.dim = true;
    } else if (code === 3) {
      style.italic = true;
    } else if (code === 4) {
      style.underline = true;
    } else if (code === 7) {
      style.inverse = true;
    } else if (code === 22) {
      style.bold = false;
      style.dim = false;
    } else if (code === 23) {
      style.italic = false;
    } else if (code === 24) {
      style.underline = false;
    } else if (code === 27) {
      style.inverse = false;
    } else if (code >= 30 && code <= 37) {
      style.fg = STANDARD_COLORS[code - 30];
    } else if (code === 39) {
      style.fg = null;
    } else if (code >= 40 && code <= 47) {
      style.bg = STANDARD_COLORS[code - 40];
    } else if (code === 49) {
      style.bg = null;
    } else if (code >= 90 && code <= 97) {
      style.fg = BRIGHT_COLORS[code - 90];
    } else if (code >= 100 && code <= 107) {
      style.bg = BRIGHT_COLORS[code - 100];
    } else if (code === 38 || code === 48) {
      const isFg = code === 38;
      const mode = codes[i + 1];
      if (mode === 5 && i + 2 < codes.length) {
        const col = color256(codes[i + 2]);
        if (isFg) style.fg = col;
        else style.bg = col;
        i += 2;
      } else if (mode === 2 && i + 4 < codes.length) {
        const r = Math.max(0, Math.min(255, codes[i + 2]));
        const g = Math.max(0, Math.min(255, codes[i + 3]));
        const b = Math.max(0, Math.min(255, codes[i + 4]));
        const col = `rgb(${r}, ${g}, ${b})`;
        if (isFg) style.fg = col;
        else style.bg = col;
        i += 4;
      }
    }
  }
}

const ANSI_SEQ_RE = /\x1b(?:\[([0-9;]*)([ -/]*[@-~])|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g;

/**
 * Parses ANSI SGR escape sequences into structured styled spans while stripping
 * non-SGR control escapes. Safe for DOM rendering via textContent.
 */
export function parseAnsi(input: string, initialStyle?: AnsiStyle): { spans: AnsiSpan[]; endStyle: AnsiStyle } {
  const style = initialStyle ? cloneStyle(initialStyle) : defaultAnsiStyle();
  const spans: AnsiSpan[] = [];

  ANSI_SEQ_RE.lastIndex = 0;
  let lastIndex = 0;
  let match: RegExpExecArray | null;

  while ((match = ANSI_SEQ_RE.exec(input)) !== null) {
    if (match.index > lastIndex) {
      spans.push({ text: input.slice(lastIndex, match.index), style: cloneStyle(style) });
    }
    const params = match[1];
    const finalByte = match[2];
    if (finalByte === 'm') {
      const codes = params === '' ? [0] : params.split(';').map((p) => (p === '' ? 0 : parseInt(p, 10) || 0));
      applySGR(codes, style);
    }
    lastIndex = ANSI_SEQ_RE.lastIndex;
  }

  if (lastIndex < input.length) {
    spans.push({ text: input.slice(lastIndex), style: cloneStyle(style) });
  }
  return { spans, endStyle: style };
}

export function stripAnsi(input: string): string {
  if (!input.includes('\x1b')) return input;
  return input.replace(ANSI_SEQ_RE, '');
}
