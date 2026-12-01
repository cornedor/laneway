// Kitty graphics for the browser terminal (lib/term.js). xterm.js 6.0 drops APC sequences, and the multiplexer shows a
// pane's images the way it does in any outer terminal: it uploads each image once (a=t, direct, base64), makes a
// virtual placement (a=p,U=1 with c×r cells) and draws the covered cells as unicode placeholders: U+10EEEE with the
// image id in the foreground colour, the placement id in the underline colour and the cell's row and column as
// diacritics.
//
//   const g = kittyGraphics(term);   bytes = g.filter(bytes) before term.write · g.clear() · g.dispose()
//
// filter() takes the graphics commands out of the stream (also split over several chunks) and keeps the images, and
// conceals the placeholders (SGR 8), so xterm draws no tofu for them; a canvas over the terminal's screen draws the
// image slice of every placeholder cell in view. Covered: transmit (a=t,
// a=T's transmit part) by direct base64 as PNG, RGB or RGBA, zlib or not, in chunks; virtual placements; delete (a=d)
// by image id or all. Not covered, as the multiplexer doesn't send them to a browser: file and shared-memory
// transmission, placements at the cursor (used only for images under text), animation and replies to queries.
const ESC = 0x1b, APC = 0x5f, BSL = 0x5c, G = 0x47;
const PLACEHOLDER = 0x10eeee;
const MAX_CMD = 64 << 20; // one command's bytes; past it the command is dropped
const MAX_IMAGES = 128;
const EMPTY = new Uint8Array(0);
const DEC = new TextDecoder();

// The row/column diacritics, in order (kitty's rowcolumn-diacritics.txt): a diacritic's index is its value.
const DIACRITICS = [
  0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F, 0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352,
  0x0357, 0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369, 0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F,
  0x0483, 0x0484, 0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597, 0x0598, 0x0599, 0x059C, 0x059D, 0x059E,
  0x059F, 0x05A0, 0x05A1, 0x05A8, 0x05A9, 0x05AB, 0x05AC, 0x05AF, 0x05C4, 0x0610, 0x0611, 0x0612, 0x0613, 0x0614, 0x0615,
  0x0616, 0x0617, 0x0657, 0x0658, 0x0659, 0x065A, 0x065B, 0x065D, 0x065E, 0x06D6, 0x06D7, 0x06D8, 0x06D9, 0x06DA, 0x06DB,
  0x06DC, 0x06DF, 0x06E0, 0x06E1, 0x06E2, 0x06E4, 0x06E7, 0x06E8, 0x06EB, 0x06EC, 0x0730, 0x0732, 0x0733, 0x0735, 0x0736,
  0x073A, 0x073D, 0x073F, 0x0740, 0x0741, 0x0743, 0x0745, 0x0747, 0x0749, 0x074A, 0x07EB, 0x07EC, 0x07ED, 0x07EE, 0x07EF,
  0x07F0, 0x07F1, 0x07F3, 0x0816, 0x0817, 0x0818, 0x0819, 0x081B, 0x081C, 0x081D, 0x081E, 0x081F, 0x0820, 0x0821, 0x0822,
  0x0823, 0x0825, 0x0826, 0x0827, 0x0829, 0x082A, 0x082B, 0x082C, 0x082D, 0x0951, 0x0953, 0x0954, 0x0F82, 0x0F83, 0x0F86,
  0x0F87, 0x135D, 0x135E, 0x135F, 0x17DD, 0x193A, 0x1A17, 0x1A75, 0x1A76, 0x1A77, 0x1A78, 0x1A79, 0x1A7A, 0x1A7B, 0x1A7C,
  0x1B6B, 0x1B6D, 0x1B6E, 0x1B6F, 0x1B70, 0x1B71, 0x1B72, 0x1B73, 0x1CD0, 0x1CD1, 0x1CD2, 0x1CDA, 0x1CDB, 0x1CE0, 0x1DC0,
  0x1DC1, 0x1DC3, 0x1DC4, 0x1DC5, 0x1DC6, 0x1DC7, 0x1DC8, 0x1DC9, 0x1DCB, 0x1DCC, 0x1DD1, 0x1DD2, 0x1DD3, 0x1DD4, 0x1DD5,
  0x1DD6, 0x1DD7, 0x1DD8, 0x1DD9, 0x1DDA, 0x1DDB, 0x1DDC, 0x1DDD, 0x1DDE, 0x1DDF, 0x1DE0, 0x1DE1, 0x1DE2, 0x1DE3, 0x1DE4,
  0x1DE5, 0x1DE6, 0x1DFE, 0x20D0, 0x20D1, 0x20D4, 0x20D5, 0x20D6, 0x20D7, 0x20DB, 0x20DC, 0x20E1, 0x20E7, 0x20E9, 0x20F0,
  0x2CEF, 0x2CF0, 0x2CF1, 0x2DE0, 0x2DE1, 0x2DE2, 0x2DE3, 0x2DE4, 0x2DE5, 0x2DE6, 0x2DE7, 0x2DE8, 0x2DE9, 0x2DEA, 0x2DEB,
  0x2DEC, 0x2DED, 0x2DEE, 0x2DEF, 0x2DF0, 0x2DF1, 0x2DF2, 0x2DF3, 0x2DF4, 0x2DF5, 0x2DF6, 0x2DF7, 0x2DF8, 0x2DF9, 0x2DFA,
  0x2DFB, 0x2DFC, 0x2DFD, 0x2DFE, 0x2DFF, 0xA66F, 0xA67C, 0xA67D, 0xA6F0, 0xA6F1, 0xA8E0, 0xA8E1, 0xA8E2, 0xA8E3, 0xA8E4,
  0xA8E5, 0xA8E6, 0xA8E7, 0xA8E8, 0xA8E9, 0xA8EA, 0xA8EB, 0xA8EC, 0xA8ED, 0xA8EE, 0xA8EF, 0xA8F0, 0xA8F1, 0xAAB0, 0xAAB2,
  0xAAB3, 0xAAB7, 0xAAB8, 0xAABE, 0xAABF, 0xAAC1, 0xFE20, 0xFE21, 0xFE22, 0xFE23, 0xFE24, 0xFE25, 0xFE26, 0x10A0F, 0x10A38,
  0x1D185, 0x1D186, 0x1D187, 0x1D188, 0x1D189, 0x1D1AA, 0x1D1AB, 0x1D1AC, 0x1D1AD, 0x1D242, 0x1D243, 0x1D244,
];
const DIACRITIC = new Map(DIACRITICS.map((c, i) => [c, i]));

// "a=t,i=7,f=100" → {a: 't', i: 7, f: 100}: numbers where the value is one.
export function parseControl(s) {
  const o = {};
  for (const kv of s.split(',')) {
    const e = kv.indexOf('=');
    if (e < 1) continue;
    const k = kv.slice(0, e), v = kv.slice(e + 1);
    o[k] = /^-?\d+$/.test(v) ? Number(v) : v;
  }
  return o;
}

// A placeholder cell's text → {row, col, high}, -1 for a value it doesn't carry; null when it isn't a placeholder.
export function placeholderCell(chars) {
  if (!chars || chars.codePointAt(0) !== PLACEHOLDER) return null;
  const v = [-1, -1, -1];
  let i = 0;
  for (const ch of chars.slice(2)) { if (i > 2) break; const d = DIACRITIC.get(ch.codePointAt(0)); v[i++] = d === undefined ? -1 : d; }
  return { row: v[0], col: v[1], high: v[2] };
}

// Splits a byte stream into the bytes the terminal gets and the graphics commands in it, keeping the state between
// chunks. Every APC (ESC _ … ESC \) is taken out (xterm ignores them anyway); onCommand gets the ones that start with G.
export function apcSplitter(onCommand) {
  let state = 0; // 0 text · 1 ESC seen · 2 in APC · 3 ESC seen in APC
  let parts = [], size = 0;
  const keep = b => { if (size <= MAX_CMD) parts.push(b.slice()); size += b.length; };
  function finish() {
    const ps = parts; parts = [];
    if (size > MAX_CMD || !size) return;
    const all = ps.length === 1 ? ps[0] : new Uint8Array(size);
    if (ps.length > 1) { let o = 0; for (const p of ps) { all.set(p, o); o += p.length; } }
    if (all[0] !== G) return;
    const semi = all.indexOf(0x3b);
    onCommand(parseControl(DEC.decode(all.subarray(1, semi < 0 ? all.length : semi))), semi < 0 ? '' : DEC.decode(all.subarray(semi + 1)));
  }
  return bytes => {
    const len = bytes.length;
    if (!len) return bytes;
    // Fast path: plain text / ANSI without any ESC _ (or trailing ESC).
    if (state === 0) {
      let hasApc = bytes[len - 1] === ESC;
      if (!hasApc) {
        for (let idx = bytes.indexOf(ESC); idx >= 0; idx = bytes.indexOf(ESC, idx + 1)) {
          if (bytes[idx + 1] === APC) { hasApc = true; break; }
        }
      }
      if (!hasApc) return bytes;
    }
    // Fast path: entire chunk is APC payload with no ESC terminator.
    if (state === 2 && bytes.indexOf(ESC) < 0) { keep(bytes); return EMPTY; }

    let out = null, n = 0;
    const emit = b => { if (!out) out = new Uint8Array(len + 1); out[n++] = b; };
    const emitSlice = (a, b) => {
      if (b <= a) return;
      if (!out) out = new Uint8Array(len + 1);
      out.set(bytes.subarray(a, b), n);
      n += b - a;
    };
    let from = state >= 2 ? 0 : -1; // from: where APC content not yet kept begins in this chunk
    if (state === 3 && bytes[0] !== BSL) { keep(Uint8Array.of(ESC)); state = 2; } // that ESC was content
    for (let i = 0; i < len; i++) {
      if (state === 0) {
        const next = bytes.indexOf(ESC, i);
        if (next < 0) { emitSlice(i, len); break; }
        emitSlice(i, next);
        i = next; state = 1;
      } else if (state === 1) {
        const b = bytes[i];
        if (b === APC) { state = 2; from = i + 1; parts = []; size = 0; }
        else if (b === ESC) emit(ESC);
        else { emit(ESC); emit(b); state = 0; }
      } else if (state === 2) {
        const next = bytes.indexOf(ESC, i);
        if (next < 0) break;
        i = next; state = 3;
      } else if (bytes[i] === BSL) { // ESC \ ends the APC
        if (i - 1 > from) keep(bytes.subarray(from, i - 1));
        finish(); state = 0; from = -1;
      } else if (bytes[i] !== ESC) state = 2;
    }
    if (state >= 2) { const to = state === 3 ? len - 1 : len; if (to > from) keep(bytes.subarray(from, to)); }
    // An ESC at the very end (state 1) waits for the next chunk: it may start an APC.
    return n ? out.subarray(0, n) : EMPTY;
  };
}

// Conceals every placeholder cell (U+10EEEE and the diacritics after it) with SGR 8 … 28, keeping the state between
// chunks. A concealed cell keeps its text, colours and diacritics in xterm's buffer (the canvas reads them) but no
// glyph is drawn: the fonts have none, and the tofu stuck out past the image. The 28 comes after the diacritics, not
// between them and their placeholder: an escape there splits them into cells of their own.
const ON = [ESC, 0x5b, 0x38, 0x6d], OFF = [ESC, 0x5b, 0x32, 0x38, 0x6d];
const utf8Len = b => b < 0x80 ? 1 : b >= 0xf0 && b < 0xf8 ? 4 : b >= 0xe0 ? 3 : b >= 0xc0 ? 2 : 1;
export function placeholderConcealer() {
  let on = false, pend = []; // pend: the bytes of a character split over chunks
  return bytes => {
    const len = bytes.length;
    if (!len) return bytes;
    // Fast path: U+10EEEE starts with 0xf4 in UTF-8; when not concealing and no pending bytes, skip scanning.
    if (!on && !pend.length && bytes.indexOf(0xf4) < 0) return bytes;
    const out = new Uint8Array((pend.length + len) * 3 + 16);
    let n = 0;
    const put = a => { for (let j = 0; j < a.length; j++) out[n++] = a[j]; };
    const char = (cs, cp) => {
      if (cp === PLACEHOLDER) { if (!on) put(ON); on = true; }
      else if (on && !DIACRITIC.has(cp)) { put(OFF); on = false; }
      put(cs);
    };
    for (let i = 0; i < len; i++) {
      const b = bytes[i];
      if (pend.length && (b & 0xc0) !== 0x80) { char(pend, -1); pend = []; } // a broken character: as it came
      if (!pend.length && b < 0x80) {
        if (on) { put(OFF); on = false; }
        out[n++] = b;
        continue;
      }
      if (!pend.length && utf8Len(b) === 1) {
        if (on) { put(OFF); on = false; }
        out[n++] = b;
        continue;
      }
      pend.push(b);
      const ulen = utf8Len(pend[0]);
      if (pend.length < ulen) continue;
      let cp = pend[0] & (0xff >> (ulen + 1));
      for (let k = 1; k < ulen; k++) cp = cp << 6 | pend[k] & 0x3f;
      char(pend, cp); pend = [];
    }
    return out.subarray(0, n);
  };
}

function b64(s) {
  if (typeof Uint8Array.fromBase64 === 'function') {
    try { return Uint8Array.fromBase64(s); } catch (e) { /* fall back if whitespace/non-b64 chars */ }
  }
  const clean = /[^A-Za-z0-9+/=]/.test(s) ? s.replace(/[^A-Za-z0-9+/]/g, '') : s;
  const bin = atob(clean);
  const u = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) u[i] = bin.charCodeAt(i);
  return u;
}

async function inflate(bytes) {
  const s = new Blob([bytes]).stream().pipeThrough(new DecompressionStream('deflate'));
  return new Uint8Array(await new Response(s).arrayBuffer());
}

// The image of a finished transmission, as an ImageBitmap.
async function decode({ f = 32, s = 0, v = 0, o = '' }, data) {
  if (o === 'z') data = await inflate(data);
  if (f === 100) return createImageBitmap(new Blob([data], { type: 'image/png' }));
  const ch = f === 24 ? 3 : f === 32 ? 4 : 0;
  if (!ch || !s || !v || data.length < s * v * ch) throw new Error('kitty: bad pixel data');
  if (ch === 4) {
    return createImageBitmap(new ImageData(new Uint8ClampedArray(data.buffer, data.byteOffset, s * v * 4), s, v));
  }
  const px = new Uint8ClampedArray(s * v * 4);
  for (let i = 0, j = 0; i < s * v; i++, j += 3) {
    px[i * 4] = data[j]; px[i * 4 + 1] = data[j + 1]; px[i * 4 + 2] = data[j + 2]; px[i * 4 + 3] = 255;
  }
  return createImageBitmap(new ImageData(px, s, v));
}

export function kittyGraphics(term) {
  const images = new Map(); // image id → {bitmap: ImageBitmap|null, gen}
  const virtual = new Map(); // `${image}:${placement}` → {c, r}
  let pending = null; // a transmission in chunks: {ctl, parts: [base64]}
  let gen = 0, dead = false;

  function store(ctl, payload) {
    const id = ctl.i;
    if (!id) return; // image numbers (I=) need a reply the multiplexer never asks for
    const mine = ++gen;
    let data;
    try { data = b64(payload); } catch (e) { return; }
    const im = { bitmap: null, gen: mine };
    const old = images.get(id); if (old) { images.delete(id); old.bitmap?.close(); }
    images.set(id, im);
    while (images.size > MAX_IMAGES) { const [k, v] = images.entries().next().value; images.delete(k); v.bitmap?.close(); }
    decode(ctl, data).then(bm => {
      if (dead || images.get(id) !== im) { bm.close(); return; }
      im.bitmap = bm; redraw();
    }).catch(() => { if (images.get(id) === im) images.delete(id); });
  }

  function remove(ctl) {
    const d = ctl.d || 'a', all = d === 'a' || d === 'A', free = d === 'A' || d === 'I';
    if (!all && d !== 'i' && d !== 'I') return; // other selectors: not sent
    for (const k of [...virtual.keys()]) {
      const [im, pl] = k.split(':').map(Number);
      if (all || im === ctl.i && (!ctl.p || pl === ctl.p)) virtual.delete(k);
    }
    if (free) for (const [k, v] of [...images]) if (all || k === ctl.i) { images.delete(k); v.bitmap?.close(); }
    redraw();
  }

  function command(ctl, payload) {
    if (pending) { // the chunks after the first carry only m (and q)
      pending.parts.push(payload);
      if (ctl.m === 1) return;
      const p = pending; pending = null;
      store(p.ctl, p.parts.join(''));
      if (p.ctl.a === 'T' && p.ctl.U === 1 && p.ctl.i) {
        virtual.set(p.ctl.i + ':' + (p.ctl.p || 0), { c: p.ctl.c || 0, r: p.ctl.r || 0 });
        redraw();
      }
      return;
    }
    const a = ctl.a || 't';
    if (a === 't' || a === 'T') {
      if ((ctl.t || 'd') !== 'd') return; // a file or shared memory: not readable here (api_terminal.go sets DROVER_INLINE_IMAGES)
      if (ctl.m === 1) { pending = { ctl, parts: [payload] }; return; }
      store(ctl, payload);
      if (a === 'T' && ctl.U === 1 && ctl.i) {
        virtual.set(ctl.i + ':' + (ctl.p || 0), { c: ctl.c || 0, r: ctl.r || 0 });
        redraw();
      }
      return;
    }
    if (a === 'p' && ctl.U === 1 && ctl.i) {
      virtual.set(ctl.i + ':' + (ctl.p || 0), { c: ctl.c || 0, r: ctl.r || 0 });
      return redraw();
    }
    if (a === 'd') remove(ctl);
  }

  let split = apcSplitter(command), conceal = placeholderConcealer();

  // ---- drawing: a canvas over the screen, redrawn after xterm renders
  const canvas = document.createElement('canvas');
  canvas.className = 'kitty-gfx';
  canvas.style.cssText = 'position:absolute;left:0;top:0;pointer-events:none;z-index:5';
  const ctx = canvas.getContext('2d');
  let raf = 0, lastSig = '';
  function redraw() { if (!dead && !raf) raf = requestAnimationFrame(draw); }

  function placementFor(image, placement) {
    if (placement) { const v = virtual.get(image + ':' + placement); if (v) return v; }
    let last = null; // no or an unknown placement id: the image's placement, when it has one
    for (const [k, v] of virtual) if (k.startsWith(image + ':')) last = v;
    return last;
  }

  function draw() {
    raf = 0;
    const screen = term.element?.querySelector('.xterm-screen');
    if (!screen || !images.size || !virtual.size) {
      if (lastSig) { ctx.clearRect(0, 0, canvas.width, canvas.height); lastSig = ''; }
      return;
    }
    const W = screen.clientWidth, H = screen.clientHeight, dpr = devicePixelRatio || 1;
    if (!W || !H) return;

    // Collect visible placeholder runs and merge vertically adjacent rows of the same placement into one rect.
    const rects = [];
    let prevRow = [];
    const buf = term.buffer.active;
    let cell;
    for (let y = 0; y < term.rows; y++) {
      const line = buf.getLine(buf.viewportY + y);
      if (!line || !line.translateToString(true).includes('\u{10EEEE}')) { prevRow = []; continue; }
      const curRow = [];
      let run = null;
      const flush = () => {
        if (!run) return;
        const match = prevRow.find(r =>
          r.image === run.image && r.placement === run.placement &&
          r.x === run.x && r.n === run.n && r.col === run.col &&
          r.row + r.rows === run.row && r.y + r.rows === y
        );
        if (match) { match.rows++; curRow.push(match); }
        else { run.y = y; run.rows = 1; rects.push(run); curRow.push(run); }
        run = null;
      };
      for (let x = 0; x < term.cols; x++) {
        cell = line.getCell(x, cell);
        const p = cell && placeholderCell(cell.getChars());
        if (!p) { flush(); continue; }
        const image = imageId(cell, p.high), placement = placementId(cell);
        const prev = run && run.image === image && run.placement === placement ? run : null;
        const row = p.row >= 0 ? p.row : prev ? prev.row : 0;
        const col = p.col >= 0 ? p.col : prev && prev.row === row ? prev.col + (x - prev.x) : 0;
        if (prev && prev.row === row && prev.col + (x - prev.x) === col) { run.n++; continue; }
        flush();
        run = { image, placement, row, col, x, n: 1 };
      }
      flush();
      prevRow = curRow;
    }

    // Build a signature of what will be drawn; skip canvas work when nothing changed (e.g. cursor blink).
    let sig = '';
    const paintable = [];
    for (let i = 0; i < rects.length; i++) {
      const r = rects[i], im = images.get(r.image), v = placementFor(r.image, r.placement);
      if (!im?.bitmap || !v) continue;
      paintable.push([r, im.bitmap, v]);
      sig += `${r.image}:${im.gen}:${v.c}x${v.r}:${r.x},${r.y},${r.n},${r.rows},${r.col},${r.row};`;
    }
    if (sig) sig = `${W}x${H}@${dpr}|${term.cols}x${term.rows}|` + sig;
    if (sig === lastSig) return;
    lastSig = sig;

    if (!paintable.length) { ctx.clearRect(0, 0, canvas.width, canvas.height); return; }
    if (canvas.parentNode !== screen) screen.append(canvas);
    if (canvas.width !== Math.round(W * dpr) || canvas.height !== Math.round(H * dpr)) {
      canvas.width = Math.round(W * dpr); canvas.height = Math.round(H * dpr);
      canvas.style.width = W + 'px'; canvas.style.height = H + 'px';
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, W, H);
    const cw = W / term.cols, chh = H / term.rows;
    for (let i = 0; i < paintable.length; i++) {
      const [r, bm, v] = paintable[i];
      const c = v.c || Math.ceil(bm.width / cw), rows = v.r || Math.ceil(bm.height / chh);
      // Kitty fits the image in the placement's c×r cells, keeping its aspect ratio, centred.
      const bw = c * cw, bh = rows * chh, k = Math.min(bw / bm.width, bh / bm.height);
      const dw = bm.width * k, dh = bm.height * k;
      const ox = r.x * cw - r.col * cw + (bw - dw) / 2, oy = r.y * chh - r.row * chh + (bh - dh) / 2;
      ctx.save();
      ctx.beginPath(); ctx.rect(r.x * cw, r.y * chh, r.n * cw, r.rows * chh); ctx.clip();
      ctx.drawImage(bm, ox, oy, dw, dh);
      ctx.restore();
    }
  }

  const offRender = term.onRender(redraw);
  const offScroll = term.onScroll(redraw);
  const offResize = term.onResize(redraw);

  return {
    filter: bytes => conceal(split(bytes)),
    // Forget every image, placement and stream state (a new pane on a clean screen).
    clear() {
      pending = null; split = apcSplitter(command); conceal = placeholderConcealer();
      for (const v of images.values()) v.bitmap?.close(); images.clear(); virtual.clear(); redraw();
    },
    redraw,
    dispose() {
      dead = true; cancelAnimationFrame(raf); offRender.dispose(); offScroll.dispose(); offResize.dispose();
      for (const v of images.values()) v.bitmap?.close(); images.clear(); virtual.clear(); canvas.remove();
    },
  };
}

// The image id: the foreground colour (24-bit, or a 256-colour index), with the third diacritic as its high byte.
function imageId(cell, high) {
  const lo = cell.isFgRGB() ? cell.getFgColor() : cell.isFgPalette() ? cell.getFgColor() : 0;
  return ((high > 0 ? high : 0) * 0x1000000) + lo;
}

// The placement id: the underline colour. Not in xterm's public cell API; the cell object it hands out has it.
function placementId(cell) {
  try {
    if (cell.isUnderlineColorRGB?.() || cell.isUnderlineColorPalette?.()) return cell.getUnderlineColor() & 0xffffff;
  } catch (e) { /* not there */ }
  return 0;
}
