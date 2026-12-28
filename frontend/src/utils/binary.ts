export type BinaryFormat = 'hex' | 'dec' | 'bin' | 'escape';
export type ChecksumMode = 'none' | 'sum8' | 'xor8' | 'crc8' | 'crc16_modbus' | 'crc16_ccitt' | 'crc32';

export interface ParseResult {
  bytes: Uint8Array;
  error: string | null;
}

export function parseBytes(format: BinaryFormat, input: string): ParseResult {
  try {
    switch (format) {
      case 'hex':
        return { bytes: parseHex(input), error: null };
      case 'dec':
        return { bytes: parseDec(input), error: null };
      case 'bin':
        return { bytes: parseBin(input), error: null };
      case 'escape':
        return { bytes: parseEscape(input), error: null };
      default:
        return { bytes: new Uint8Array(), error: `Unsupported format: ${format}` };
    }
  } catch (err) {
    return { bytes: new Uint8Array(), error: err instanceof Error ? err.message : String(err) };
  }
}

function parseHex(input: string): Uint8Array {
  const cleaned = input
    .replace(/0[xX]/g, ' ')
    .replace(/[,:;\t\r\n]/g, ' ')
    .replace(/_/g, '');
  const tokens = cleaned.trim().split(/\s+/).filter(Boolean);
  const out: number[] = [];
  for (const tok of tokens) {
    if (!/^[0-9a-fA-F]+$/.test(tok)) {
      throw new Error(`Invalid hex token "${tok}"`);
    }
    if (tok.length === 1) {
      out.push(parseInt(tok, 16));
      continue;
    }
    if (tok.length % 2 !== 0) {
      throw new Error(`Hex token "${tok}" has odd length`);
    }
    for (let i = 0; i < tok.length; i += 2) {
      out.push(parseInt(tok.slice(i, i + 2), 16));
    }
  }
  return new Uint8Array(out);
}

function parseDec(input: string): Uint8Array {
  const tokens = input.replace(/[,;\t\r\n]/g, ' ').trim().split(/\s+/).filter(Boolean);
  const out: number[] = [];
  for (const tok of tokens) {
    if (!/^\d+$/.test(tok)) {
      throw new Error(`Invalid decimal byte "${tok}"`);
    }
    const v = parseInt(tok, 10);
    if (v < 0 || v > 255) {
      throw new Error(`Decimal byte ${tok} out of range (0..255)`);
    }
    out.push(v);
  }
  return new Uint8Array(out);
}

function parseBin(input: string): Uint8Array {
  const tokens = input.replace(/[,;\t\r\n]/g, ' ').replace(/_/g, '').trim().split(/\s+/).filter(Boolean);
  const out: number[] = [];
  for (const tok of tokens) {
    const t = tok.replace(/^0[bB]/, '');
    if (!/^[01]{1,8}$/.test(t)) {
      throw new Error(`Invalid binary byte "${tok}" (expected 1..8 bits)`);
    }
    out.push(parseInt(t, 2));
  }
  return new Uint8Array(out);
}

function parseEscape(input: string): Uint8Array {
  const out: number[] = [];
  for (let i = 0; i < input.length; i++) {
    if (input[i] !== '\\') {
      const code = input.charCodeAt(i);
      if (code < 128) {
        out.push(code);
      } else {
        const enc = new TextEncoder().encode(input[i]);
        for (const b of enc) out.push(b);
      }
      continue;
    }
    i++;
    if (i >= input.length) throw new Error('Trailing backslash');
    const c = input[i];
    if (c === 'r') out.push(0x0d);
    else if (c === 'n') out.push(0x0a);
    else if (c === 't') out.push(0x09);
    else if (c === '0') out.push(0x00);
    else if (c === '\\') out.push(0x5c);
    else if (c === 'x' || c === 'X') {
      if (i + 2 >= input.length) throw new Error('Incomplete \\xHH escape');
      const hex = input.slice(i + 1, i + 3);
      if (!/^[0-9a-fA-F]{2}$/.test(hex)) throw new Error(`Invalid escape \\x${hex}`);
      out.push(parseInt(hex, 16));
      i += 2;
    } else {
      throw new Error(`Unsupported escape \\${c}`);
    }
  }
  return new Uint8Array(out);
}

export function sum8(data: Uint8Array): number {
  let s = 0;
  for (let i = 0; i < data.length; i++) s = (s + data[i]) & 0xff;
  return s;
}

export function xor8(data: Uint8Array): number {
  let x = 0;
  for (let i = 0; i < data.length; i++) x ^= data[i];
  return x & 0xff;
}

export function crc8(data: Uint8Array): number {
  let crc = 0;
  for (let i = 0; i < data.length; i++) {
    crc ^= data[i];
    for (let b = 0; b < 8; b++) {
      crc = (crc & 0x80) !== 0 ? ((crc << 1) ^ 0x07) & 0xff : (crc << 1) & 0xff;
    }
  }
  return crc;
}

export function crc16Modbus(data: Uint8Array): number {
  let crc = 0xffff;
  for (let i = 0; i < data.length; i++) {
    crc ^= data[i];
    for (let b = 0; b < 8; b++) {
      crc = (crc & 1) !== 0 ? ((crc >>> 1) ^ 0xa001) & 0xffff : (crc >>> 1) & 0xffff;
    }
  }
  return crc;
}

export function crc16CCITT(data: Uint8Array): number {
  let crc = 0xffff;
  for (let i = 0; i < data.length; i++) {
    crc ^= data[i] << 8;
    for (let b = 0; b < 8; b++) {
      crc = (crc & 0x8000) !== 0 ? ((crc << 1) ^ 0x1021) & 0xffff : (crc << 1) & 0xffff;
    }
  }
  return crc;
}

const CRC32_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let j = 0; j < 8; j++) {
      c = (c & 1) !== 0 ? (0xedb88320 ^ (c >>> 1)) >>> 0 : (c >>> 1) >>> 0;
    }
    table[i] = c >>> 0;
  }
  return table;
})();

export function crc32IEEE(data: Uint8Array): number {
  let crc = 0xffffffff;
  for (let i = 0; i < data.length; i++) {
    crc = CRC32_TABLE[(crc ^ data[i]) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

export function appendChecksum(data: Uint8Array, mode: ChecksumMode): Uint8Array {
  if (mode === 'none') return data;
  const append = (extra: number[]): Uint8Array => {
    const out = new Uint8Array(data.length + extra.length);
    out.set(data, 0);
    out.set(extra, data.length);
    return out;
  };
  switch (mode) {
    case 'sum8':
      return append([sum8(data)]);
    case 'xor8':
      return append([xor8(data)]);
    case 'crc8':
      return append([crc8(data)]);
    case 'crc16_modbus': {
      const c = crc16Modbus(data);
      return append([c & 0xff, (c >>> 8) & 0xff]);
    }
    case 'crc16_ccitt': {
      const c = crc16CCITT(data);
      return append([(c >>> 8) & 0xff, c & 0xff]);
    }
    case 'crc32': {
      const c = crc32IEEE(data);
      return append([c & 0xff, (c >>> 8) & 0xff, (c >>> 16) & 0xff, (c >>> 24) & 0xff]);
    }
    default:
      return data;
  }
}

export interface InspectedValues {
  hex: string;
  bin: string;
  ascii: string;
  u8: number;
  i8: number;
  u16le?: number;
  i16le?: number;
  u16be?: number;
  i16be?: number;
  u32le?: number;
  i32le?: number;
  u32be?: number;
  i32be?: number;
  f32le?: string;
  f32be?: string;
  f64le?: string;
  f64be?: string;
  sum8: string;
  xor8: string;
  crc16Modbus: string;
  crc32: string;
}

export function inspectBytes(data: Uint8Array): InspectedValues | null {
  if (data.length === 0) return null;
  const dv = new DataView(data.buffer, data.byteOffset, data.byteLength);
  const res: InspectedValues = {
    hex: bytesToHex(data),
    bin: Array.from(data.slice(0, 4)).map((b) => b.toString(2).padStart(8, '0')).join(' '),
    ascii: bytesToAscii(data),
    u8: dv.getUint8(0),
    i8: dv.getInt8(0),
    sum8: '0x' + sum8(data).toString(16).toUpperCase().padStart(2, '0'),
    xor8: '0x' + xor8(data).toString(16).toUpperCase().padStart(2, '0'),
    crc16Modbus: '0x' + crc16Modbus(data).toString(16).toUpperCase().padStart(4, '0'),
    crc32: '0x' + crc32IEEE(data).toString(16).toUpperCase().padStart(8, '0'),
  };
  if (data.length >= 2) {
    res.u16le = dv.getUint16(0, true);
    res.i16le = dv.getInt16(0, true);
    res.u16be = dv.getUint16(0, false);
    res.i16be = dv.getInt16(0, false);
  }
  if (data.length >= 4) {
    res.u32le = dv.getUint32(0, true);
    res.i32le = dv.getInt32(0, true);
    res.u32be = dv.getUint32(0, false);
    res.i32be = dv.getInt32(0, false);
    res.f32le = dv.getFloat32(0, true).toPrecision(6);
    res.f32be = dv.getFloat32(0, false).toPrecision(6);
  }
  if (data.length >= 8) {
    res.f64le = dv.getFloat64(0, true).toPrecision(8);
    res.f64be = dv.getFloat64(0, false).toPrecision(8);
  }
  return res;
}

export function bytesToHex(data: Uint8Array): string {
  const parts: string[] = [];
  for (let i = 0; i < data.length; i++) {
    parts.push(data[i].toString(16).toUpperCase().padStart(2, '0'));
  }
  return parts.join(' ');
}

export function bytesToAscii(data: Uint8Array): string {
  let out = '';
  for (let i = 0; i < data.length; i++) {
    const b = data[i];
    out += b >= 0x20 && b <= 0x7e ? String.fromCharCode(b) : '.';
  }
  return out;
}

export function base64ToBytes(b64: string): Uint8Array {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

export function bytesToBase64(data: Uint8Array): string {
  let bin = '';
  const chunk = 0x8000;
  for (let i = 0; i < data.length; i += chunk) {
    bin += String.fromCharCode(...data.subarray(i, i + chunk));
  }
  return btoa(bin);
}
