/**
 * Placeholder pictures for mock KYC documents (an ID card and a selfie),
 * encoded as uncompressed PNG so the in-page viewer shows something
 * recognizable without bundling image files.
 */

type Rgb = readonly [number, number, number];

const CRC_TABLE = (() => {
  const t = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    t[n] = c >>> 0;
  }
  return t;
})();

function crc32(bytes: Uint8Array) {
  let c = 0xffffffff;
  for (const b of bytes) c = CRC_TABLE[(c ^ b) & 0xff]! ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

function adler32(bytes: Uint8Array) {
  let a = 1;
  let b = 0;
  for (const x of bytes) {
    a = (a + x) % 65521;
    b = (b + a) % 65521;
  }
  return ((b << 16) | a) >>> 0;
}

function u32(n: number) {
  return [(n >>> 24) & 0xff, (n >>> 16) & 0xff, (n >>> 8) & 0xff, n & 0xff];
}

function chunk(type: string, data: Uint8Array): number[] {
  const typed = new Uint8Array(4 + data.length);
  typed.set([...type].map((c) => c.charCodeAt(0)));
  typed.set(data, 4);
  return [...u32(data.length), ...typed, ...u32(crc32(typed))];
}

/** zlib stream of stored (uncompressed) deflate blocks. */
function zlibStored(raw: Uint8Array) {
  const out: number[] = [0x78, 0x01];
  for (let i = 0; i < raw.length || i === 0; i += 65535) {
    const block = raw.subarray(i, Math.min(i + 65535, raw.length));
    const last = i + 65535 >= raw.length ? 1 : 0;
    out.push(last, block.length & 0xff, block.length >>> 8, ~block.length & 0xff, (~block.length >>> 8) & 0xff, ...block);
  }
  out.push(...u32(adler32(raw)));
  return new Uint8Array(out);
}

function encodePng(width: number, height: number, pixel: (x: number, y: number) => Rgb): Uint8Array<ArrayBuffer> {
  const raw = new Uint8Array(height * (width * 3 + 1));
  let o = 0;
  for (let y = 0; y < height; y++) {
    raw[o++] = 0; // filter: none
    for (let x = 0; x < width; x++) {
      const [r, g, b] = pixel(x, y);
      raw[o++] = r;
      raw[o++] = g;
      raw[o++] = b;
    }
  }
  const header = new Uint8Array([...u32(width), ...u32(height), 8, 2, 0, 0, 0]);
  const bytes = [
    0x89,
    0x50,
    0x4e,
    0x47,
    0x0d,
    0x0a,
    0x1a,
    0x0a,
    ...chunk('IHDR', header),
    ...chunk('IDAT', zlibStored(raw)),
    ...chunk('IEND', new Uint8Array()),
  ];
  return new Uint8Array(bytes);
}

const BG: Rgb = [238, 242, 247];
const BAND: Rgb = [30, 64, 110];
const PHOTO: Rgb = [184, 194, 204];
const INK: Rgb = [90, 100, 115];
const SKIN: Rgb = [214, 176, 150];
const HAIR: Rgb = [60, 45, 40];

const inRect = (x: number, y: number, x0: number, y0: number, x1: number, y1: number) => x >= x0 && x < x1 && y >= y0 && y < y1;

let card: Uint8Array<ArrayBuffer> | null = null;
let selfie: Uint8Array<ArrayBuffer> | null = null;

/** A national-card-like picture (RTL: photo on the right). */
export function sampleCardPng() {
  card ??= encodePng(360, 228, (x, y) => {
    if (y < 40) return BAND;
    if (inRect(x, y, 256, 60, 336, 160)) return PHOTO;
    for (const [i, top] of [70, 95, 120, 145].entries()) if (inRect(x, y, 40 + i * 12, top, 230, top + 10)) return INK;
    if (inRect(x, y, 24, 190, 336, 204)) return PHOTO;
    return BG;
  });
  return card;
}

/** A selfie-like picture (a face in front of a plain wall). */
export function sampleSelfiePng() {
  selfie ??= encodePng(240, 300, (x, y) => {
    const dx = x - 120;
    const face = (dx * dx) / (70 * 70) + ((y - 140) * (y - 140)) / (90 * 90) <= 1;
    const hair = (dx * dx) / (78 * 78) + ((y - 110) * (y - 110)) / (78 * 78) <= 1 && y < 105;
    const body = y > 235 && Math.abs(dx) < 110 - (300 - y) * 0.4;
    if (hair) return HAIR;
    if (face) return SKIN;
    if (body) return BAND;
    return BG;
  });
  return selfie;
}
