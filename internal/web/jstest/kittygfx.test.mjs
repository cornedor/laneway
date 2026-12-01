import { test } from 'node:test';
import assert from 'node:assert/strict';

const { parseControl, placeholderCell, apcSplitter, placeholderConcealer, kittyGraphics } = await import('../static/js/lib/kittygfx.js');

const enc = new TextEncoder();
const dec = new TextDecoder();

test('parseControl parses numbers and strings', () => {
  assert.deepEqual(parseControl('a=t,i=7,f=100,o=z,x=-1'), { a: 't', i: 7, f: 100, o: 'z', x: -1 });
  assert.deepEqual(parseControl(''), {});
});

test('placeholderCell extracts row, col and high-byte diacritics', () => {
  assert.equal(placeholderCell('a'), null);
  assert.deepEqual(placeholderCell('\u{10EEEE}'), { row: -1, col: -1, high: -1 });
  // U+0305 = 0, U+030D = 1, U+030E = 2
  assert.deepEqual(placeholderCell('\u{10EEEE}\u0305\u030D\u030E'), { row: 0, col: 1, high: 2 });
});

test('apcSplitter strips kitty graphics APC across chunks and passes other bytes', () => {
  const cmds = [];
  const split = apcSplitter((ctl, payload) => cmds.push({ ctl, payload }));
  const stream = enc.encode('hi\x1b_Ga=t,i=3,f=100;YWJj\x1b\\bye');
  // Feed in tiny chunks to exercise cross-chunk ESC / APC boundaries.
  const out = [];
  for (let i = 0; i < stream.length; i += 2) {
    out.push(dec.decode(split(stream.subarray(i, i + 2))));
  }
  assert.equal(out.join(''), 'hibye');
  assert.deepEqual(cmds, [{ ctl: { a: 't', i: 3, f: 100 }, payload: 'YWJj' }]);
});

test('placeholderConcealer wraps U+10EEEE and its diacritics in SGR 8..28 across chunks', () => {
  const conceal = placeholderConcealer();
  const input = enc.encode('A\u{10EEEE}\u0305\u030DB');
  const parts = [];
  for (let i = 0; i < input.length; i++) {
    parts.push(dec.decode(conceal(input.subarray(i, i + 1))));
  }
  assert.equal(parts.join(''), 'A\x1b[8m\u{10EEEE}\u0305\u030D\x1b[28mB');
});

test('kittyGraphics clear resets split and conceal parser state', () => {
  globalThis.document = {
    createElement: () => ({ style: {}, getContext: () => ({ clearRect() {} }), remove() {} }),
  };
  globalThis.requestAnimationFrame = () => 1;
  globalThis.cancelAnimationFrame = () => {};
  const noop = () => ({ dispose() {} });
  const term = { onRender: noop, onScroll: noop, onResize: noop };
  const g = kittyGraphics(term);
  // Leave the stream mid-APC and mid-placeholder, then clear.
  g.filter(enc.encode('\u{10EEEE}\x1b_Ga=t,i=1;partial'));
  g.clear();
  // Next pane's plain text must pass through cleanly without being swallowed or prefixed with SGR 28.
  assert.equal(dec.decode(g.filter(enc.encode('hello'))), 'hello');
  g.dispose();
});

test('fast paths return original buffer when no APC or placeholder bytes are present', () => {
  const split = apcSplitter(() => { throw new Error('unexpected cmd'); });
  const conceal = placeholderConcealer();
  const plain = enc.encode('\x1b[32mhello world\x1b[0m\r\n');
  assert.equal(split(plain), plain);
  assert.equal(conceal(plain), plain);
});

test('apcSplitter handles trailing ESC followed by non-APC and multi-chunk APC payload', () => {
  const cmds = [];
  const split = apcSplitter((ctl, payload) => cmds.push({ ctl, payload }));
  const a = split(enc.encode('abc\x1b'));
  const b = split(enc.encode('[31m\x1b_Ga=t,i=2;'));
  const c = split(enc.encode('AAAA')); // pure APC payload chunk (no ESC)
  const d = split(enc.encode('BBBB\x1b\\xyz'));
  assert.equal(dec.decode(a) + dec.decode(b) + dec.decode(c) + dec.decode(d), 'abc\x1b[31mxyz');
  assert.equal(c.length, 0);
  assert.deepEqual(cmds, [{ ctl: { a: 't', i: 2 }, payload: 'AAAABBBB' }]);
});
