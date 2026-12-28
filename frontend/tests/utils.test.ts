import assert from 'node:assert/strict';
import test from 'node:test';
import { parseAnsi, stripAnsi } from '../src/utils/ansi.ts';
import {
  appendChecksum,
  bytesToHex,
  crc16CCITT,
  crc16Modbus,
  crc32IEEE,
  inspectBytes,
  parseBytes,
} from '../src/utils/binary.ts';
import { formatAxisNumber, pointsToCSV } from '../src/utils/format.ts';

test('parseAnsi parses basic, 256-color, and truecolor SGR spans', () => {
  const res = parseAnsi('\x1b[1;32mOK\x1b[0m \x1b[38;5;196mERR\x1b[38;2;10;20;30mRGB\x1b[0m');
  assert.equal(res.spans.length, 4);
  assert.equal(res.spans[0].text, 'OK');
  assert.equal(res.spans[0].style.bold, true);
  assert.equal(res.spans[0].style.fg, '#49b675');
  assert.equal(res.spans[1].text, ' ');
  assert.equal(res.spans[1].style.fg, null);
  assert.equal(res.spans[2].text, 'ERR');
  assert.equal(res.spans[2].style.fg, 'rgb(255, 0, 0)');
  assert.equal(res.spans[3].text, 'RGB');
  assert.equal(res.spans[3].style.fg, 'rgb(10, 20, 30)');
  assert.equal(stripAnsi('\x1b[31mhi\x1b[0m'), 'hi');
});

test('parseBytes supports hex, dec, bin, and escape inputs', () => {
  const hex = parseBytes('hex', '0xAA, 55:0102');
  assert.equal(hex.error, null);
  assert.equal(bytesToHex(hex.bytes), 'AA 55 01 02');

  const dec = parseBytes('dec', '0, 128 255');
  assert.equal(dec.error, null);
  assert.deepEqual(Array.from(dec.bytes), [0, 128, 255]);

  const bin = parseBytes('bin', '0b10101010 00001111');
  assert.equal(bin.error, null);
  assert.deepEqual(Array.from(bin.bytes), [0xaa, 0x0f]);

  const esc = parseBytes('escape', 'AT\\r\\n\\x00\\xFF');
  assert.equal(esc.error, null);
  assert.deepEqual(Array.from(esc.bytes), [0x41, 0x54, 0x0d, 0x0a, 0x00, 0xff]);

  assert.notEqual(parseBytes('hex', 'ABC').error, null);
  assert.notEqual(parseBytes('dec', '300').error, null);
});

test('checksums and byte inspector match standard vectors', () => {
  const vec = new TextEncoder().encode('123456789');
  assert.equal(crc16Modbus(vec), 0x4b37);
  assert.equal(crc16CCITT(vec), 0x29b1);
  assert.equal(crc32IEEE(vec), 0xcbf43926);

  const framed = appendChecksum(vec, 'crc16_modbus');
  assert.equal(framed.length, vec.length + 2);
  assert.equal(framed[9], 0x37);
  assert.equal(framed[10], 0x4b);

  const info = inspectBytes(new Uint8Array([0x00, 0x00, 0x80, 0x3f]));
  assert.ok(info);
  assert.equal(info.f32le, '1.00000');
  assert.equal(info.u8, 0);
  assert.equal(info.u16be, 0);
});

test('format helpers produce crisp CSV and axis labels', () => {
  assert.equal(formatAxisNumber(0), '0');
  assert.match(formatAxisNumber(12345678), /e\+/);
  const csv = pointsToCSV([{ index: 0, timestampMs: 0, values: { temp: 22.5, volt: 3.3 } }], ['temp', 'volt']);
  assert.ok(csv.includes('index,timestamp_iso,temp,volt'));
  assert.ok(csv.includes(',22.5,3.3'));
});
