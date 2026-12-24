// Just enough PNG to compare two screenshots: 8 bit, RGB or RGBA.
import { crc32, deflateSync, inflateSync } from 'node:zlib';

export function decode(buffer) {
  let width = 0, height = 0, channels = 4;
  const data = [];
  for (let at = 8; at < buffer.length; ) {
    const length = buffer.readUInt32BE(at);
    const type = buffer.toString('latin1', at + 4, at + 8);
    const body = buffer.subarray(at + 8, at + 8 + length);
    if (type === 'IHDR') {
      width = body.readUInt32BE(0);
      height = body.readUInt32BE(4);
      channels = body[9] === 6 ? 4 : 3;
    }
    if (type === 'IDAT') data.push(body);
    at += length + 12;
  }
  const raw = inflateSync(Buffer.concat(data));
  const stride = width * channels;
  const lines = Buffer.alloc(stride * height);
  for (let y = 0; y < height; y++) {
    const filter = raw[y * (stride + 1)];
    for (let x = 0; x < stride; x++) {
      const a = x >= channels ? lines[y * stride + x - channels] : 0;
      const b = y ? lines[(y - 1) * stride + x] : 0;
      const c = y && x >= channels ? lines[(y - 1) * stride + x - channels] : 0;
      let p = 0;
      if (filter === 1) p = a;
      else if (filter === 2) p = b;
      else if (filter === 3) p = (a + b) >> 1;
      else if (filter === 4) {
        const q = a + b - c, pa = Math.abs(q - a), pb = Math.abs(q - b), pc = Math.abs(q - c);
        p = pa <= pb && pa <= pc ? a : pb <= pc ? b : c;
      }
      lines[y * stride + x] = (raw[y * (stride + 1) + 1 + x] + p) & 255;
    }
  }
  const rgb = Buffer.alloc(width * height * 3);
  for (let i = 0; i < width * height; i++) lines.copy(rgb, i * 3, i * channels, i * channels + 3);
  return { width, height, rgb };
}

function chunk(type, body) {
  const out = Buffer.alloc(body.length + 12);
  out.writeUInt32BE(body.length, 0);
  out.write(type, 4, 'latin1');
  body.copy(out, 8);
  out.writeUInt32BE(crc32(out.subarray(4, body.length + 8)), body.length + 8);
  return out;
}

export function encode({ width, height, rgb }) {
  const head = Buffer.alloc(13);
  head.writeUInt32BE(width, 0);
  head.writeUInt32BE(height, 4);
  head.set([8, 2, 0, 0, 0], 8);
  const raw = Buffer.alloc((width * 3 + 1) * height);
  for (let y = 0; y < height; y++) rgb.copy(raw, y * (width * 3 + 1) + 1, y * width * 3, (y + 1) * width * 3);
  const sign = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]);
  return Buffer.concat([sign, chunk('IHDR', head), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
}

/** Design, app and the pixels that differ, side by side; and their share. */
export function compare(a, b, tolerance = 16) {
  const { width, height } = a;
  const gap = 16;
  const wide = width * 3 + gap * 2;
  const rgb = Buffer.alloc(wide * height * 3, 255);
  let differ = 0;
  for (let y = 0; y < height; y++) {
    a.rgb.copy(rgb, y * wide * 3, y * width * 3, (y + 1) * width * 3);
    b.rgb.copy(rgb, (y * wide + width + gap) * 3, y * width * 3, (y + 1) * width * 3);
    for (let x = 0; x < width; x++) {
      const i = (y * width + x) * 3;
      const off = [0, 1, 2].some((c) => Math.abs(a.rgb[i + c] - b.rgb[i + c]) > tolerance);
      if (off) differ++;
      const out = (y * wide + (width + gap) * 2 + x) * 3;
      rgb[out] = off ? 255 : a.rgb[i] >> 2;
      rgb[out + 1] = off ? 0 : a.rgb[i + 1] >> 2;
      rgb[out + 2] = off ? 255 : a.rgb[i + 2] >> 2;
    }
  }
  return { percent: (100 * differ) / (width * height), image: { width: wide, height, rgb } };
}
