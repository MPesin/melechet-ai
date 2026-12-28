// Rasterises the mark into PNG icons with no dependencies. Used by ./generate.mjs.
import { deflateSync, crc32 } from "node:zlib";

function chunk(type, data) {
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length);
  const body = Buffer.concat([Buffer.from(type, "ascii"), data]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(body) >>> 0);
  return Buffer.concat([len, body, crc]);
}

function png(size, rgba) {
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 6; // RGBA
  const stride = size * 4 + 1;
  const raw = Buffer.alloc(stride * size);
  for (let y = 0; y < size; y++) {
    raw[y * stride] = 0; // filter: none
    rgba.copy(raw, y * stride + 1, y * size * 4, (y + 1) * size * 4);
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(raw, { level: 9 })),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

const clamp01 = (v) => Math.max(0, Math.min(1, v));
const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
const mix = (a, b, t) => a.map((v, c) => v + (b[c] - v) * t);

// Flattens an SVG path of absolute M, L, Q and Z commands into closed polygons.
function flatten(d) {
  const tokens = d.match(/[MLQZ]|-?\d*\.?\d+/g);
  const polys = [];
  let poly = null;
  let cmd = "";
  let i = 0;
  const num = () => parseFloat(tokens[i++]);
  while (i < tokens.length) {
    if (/[MLQZ]/.test(tokens[i])) cmd = tokens[i++];
    if (cmd === "M") {
      poly = [[num(), num()]];
      polys.push(poly);
      cmd = "L";
    } else if (cmd === "L") {
      poly.push([num(), num()]);
    } else if (cmd === "Q") {
      const [x0, y0] = poly[poly.length - 1];
      const cx = num(), cy = num(), x = num(), y = num();
      for (let s = 1; s <= 8; s++) {
        const t = s / 8;
        const a = (1 - t) * (1 - t), b = 2 * (1 - t) * t, c = t * t;
        poly.push([a * x0 + b * cx + c * x, a * y0 + b * cy + c * y]);
      }
    } else if (cmd === "Z") {
      cmd = "";
    } else {
      throw new Error(`mark.json: unsupported path command near token ${i}`);
    }
  }
  return polys;
}

// Per-pixel coverage of the polygons (non-zero rule), 8 sub-rows per pixel with exact
// horizontal span coverage. `scale` shrinks the 100 x 100 box around its centre.
function coverage(polys, size, scale) {
  const cov = new Float32Array(size * size);
  const k = (size / 100) * scale;
  const off = (size - size * scale) / 2;
  const edges = [];
  for (const p of polys) {
    for (let j = 0; j < p.length; j++) {
      const [ax, ay] = p[j];
      const [bx, by] = p[(j + 1) % p.length];
      edges.push([ax * k + off, ay * k + off, bx * k + off, by * k + off]);
    }
  }
  const SUB = 8;
  for (let sy = 0; sy < size * SUB; sy++) {
    const y = (sy + 0.5) / SUB;
    const xs = [];
    for (const [ax, ay, bx, by] of edges) {
      if ((ay <= y && by > y) || (by <= y && ay > y)) {
        xs.push([ax + ((y - ay) / (by - ay)) * (bx - ax), by > ay ? 1 : -1]);
      }
    }
    xs.sort((a, b) => a[0] - b[0]);
    let wind = 0;
    const row = Math.floor(sy / SUB) * size;
    for (let j = 0; j < xs.length - 1; j++) {
      wind += xs[j][1];
      if (wind === 0) continue;
      const x0 = Math.max(0, xs[j][0]);
      const x1 = Math.min(size, xs[j + 1][0]);
      for (let px = Math.floor(x0); px < Math.ceil(x1); px++) {
        const w = Math.min(px + 1, x1) - Math.max(px, x0);
        if (w > 0) cov[row + px] += w / SUB;
      }
    }
  }
  return cov;
}

// Signed distance to a rounded square centred in the unit box.
function roundedBox(px, py, half, radius) {
  const qx = Math.abs(px - 0.5) - (half - radius);
  const qy = Math.abs(py - 0.5) - (half - radius);
  return Math.hypot(Math.max(qx, 0), Math.max(qy, 0)) + Math.min(Math.max(qx, qy), 0) - radius;
}

/**
 * Renders the mark as a PNG.
 * @param {number} size  edge length in pixels
 * @param {object} mark  mark.json
 * @param {{tile: string, edge: string, glyph: string}} colors  hex colours
 * @param {{maskable: boolean}} options  a maskable icon fills the square, drops the edge
 *   and keeps the letter inside the platform's safe zone
 */
export function renderIcon(size, mark, colors, { maskable }) {
  const tile = rgb(colors.tile);
  const edge = rgb(colors.edge);
  const glyph = rgb(colors.glyph);
  const letter = coverage(flatten(mark.glyph), size, maskable ? mark.maskableScale : 1);
  const px = 1 / size;
  const edgeHalf = 0.5 - mark.edge.inset / 100;
  const out = Buffer.alloc(size * size * 4);
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      const u = (x + 0.5) / size;
      const v = (y + 0.5) / size;
      let c = tile;
      if (!maskable) {
        const ring = Math.abs(roundedBox(u, v, edgeHalf, mark.edge.radius / 100)) - mark.edge.width / 200;
        c = mix(c, edge, clamp01(0.5 - ring / px));
      }
      c = mix(c, glyph, clamp01(letter[y * size + x]));
      const alpha = maskable ? 1 : clamp01(0.5 - roundedBox(u, v, 0.5, mark.tile.radius / 100) / px);
      const i = (y * size + x) * 4;
      for (let k = 0; k < 3; k++) out[i + k] = Math.round(c[k]);
      out[i + 3] = Math.round(alpha * 255);
    }
  }
  return png(size, out);
}
