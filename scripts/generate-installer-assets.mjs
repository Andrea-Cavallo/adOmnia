#!/usr/bin/env node
/**
 * Generates the BMP assets for the adOmnia Windows installer.
 * Style: Nothing Phone inspired — pure black, white dot-matrix, adOmnia hexagon logo.
 *
 * Outputs (to build/windows/installer/assets/):
 *   welcome.bmp   164x314  Side panel for welcome/finish pages
 *   header.bmp    150x57   Header strip for inner pages
 *   dots.bmp      32x32    Tileable dot-matrix pattern
 *
 * Run: node scripts/generate-installer-assets.mjs
 */
import { writeFileSync, mkdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..');
const OUT = join(ROOT, 'build', 'windows', 'installer', 'assets');
mkdirSync(OUT, { recursive: true });

// ── BMP writer (24-bit, bottom-up) ──────────────────────────────────────────
function writeBmp(path, width, height, pixels) {
  const rowSize = (width * 3 + 3) & ~3;
  const imageSize = rowSize * height;
  const fileSize = 54 + imageSize;
  const buf = Buffer.alloc(fileSize);

  buf.write('BM', 0);
  buf.writeUInt32LE(fileSize, 2);
  buf.writeUInt32LE(54, 10);
  buf.writeUInt32LE(40, 14);
  buf.writeInt32LE(width, 18);
  buf.writeInt32LE(height, 22);
  buf.writeUInt16LE(1, 26);
  buf.writeUInt16LE(24, 28);
  buf.writeUInt32LE(imageSize, 34);
  buf.writeInt32LE(2835, 38);
  buf.writeInt32LE(2835, 42);

  for (let y = height - 1; y >= 0; y--) {
    const rowStart = 54 + (height - 1 - y) * rowSize;
    for (let x = 0; x < width; x++) {
      const [r, g, b] = pixels[y][x];
      const off = rowStart + x * 3;
      buf[off] = b;
      buf[off + 1] = g;
      buf[off + 2] = r;
    }
  }
  writeFileSync(path, buf);
}

// ── Palette (matches frontend/src/styles/globals.css dark theme) ────────────
const BLACK = [0, 0, 0];
const SURFACE1 = [8, 8, 8];
const DOT_DIM = [28, 28, 28];
const DOT_MID = [48, 48, 48];
const WHITE = [255, 255, 255];
const GRAY = [136, 136, 136];
const BORDER = [36, 36, 36];

// ── Geometry helpers ────────────────────────────────────────────────────────
function hexPoints(cx, cy, r) {
  const pts = [];
  for (let i = 0; i < 6; i++) {
    const a = (Math.PI / 3) * i + Math.PI / 6;
    pts.push([cx + r * Math.cos(a), cy + r * Math.sin(a)]);
  }
  return pts;
}

function pointInPoly(x, y, poly) {
  let inside = false;
  for (let i = 0, j = poly.length - 1; i < poly.length; j = i++) {
    const [xi, yi] = poly[i];
    const [xj, yj] = poly[j];
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) {
      inside = !inside;
    }
  }
  return inside;
}

function fillPoly(pixels, W, H, poly, color) {
  for (let y = 0; y < H; y++) {
    for (let x = 0; x < W; x++) {
      if (pointInPoly(x, y, poly)) pixels[y][x] = color;
    }
  }
}

function drawDotGrid(pixels, W, H, spacing, radius, color) {
  for (let y = spacing / 2; y < H; y += spacing) {
    for (let x = spacing / 2; x < W; x += spacing) {
      for (let dy = -radius; dy <= radius; dy++) {
        for (let dx = -radius; dx <= radius; dx++) {
          if (dx * dx + dy * dy > radius * radius) continue;
          const px = Math.round(x + dx);
          const py = Math.round(y + dy);
          if (px >= 0 && px < W && py >= 0 && py < H) pixels[py][px] = color;
        }
      }
    }
  }
}

/** Draws the adOmnia mark: hexagon outline + two eye slits + bottom notch. */
function drawAdOmniaMark(pixels, W, H, cx, cy, size, color) {
  const outer = hexPoints(cx, cy, size);
  const inner = hexPoints(cx, cy, size - Math.max(3, size * 0.14));
  for (let y = 0; y < H; y++) {
    for (let x = 0; x < W; x++) {
      if (pointInPoly(x, y, outer) && !pointInPoly(x, y, inner)) {
        pixels[y][x] = color;
      }
    }
  }
  // Eye slits (two angled diamonds)
  const eyeW = size * 0.42;
  const eyeH = size * 0.22;
  const eyeY = cy - size * 0.08;
  for (const dir of [-1, 1]) {
    const ex = cx + dir * size * 0.28;
    for (let y = Math.floor(eyeY - eyeH); y <= eyeY + eyeH; y++) {
      for (let x = Math.floor(ex - eyeW); x <= ex + eyeW; x++) {
        if (x < 0 || x >= W || y < 0 || y >= H) continue;
        const dx = Math.abs(x - ex) / eyeW;
        const dy = Math.abs(y - eyeY) / eyeH;
        if (dx + dy < 1) pixels[y][x] = color;
      }
    }
  }
  // Bottom notch (the "chin")
  const notchW = Math.max(2, size * 0.08);
  const notchTop = cy + size * 0.55;
  const notchBot = cy + size * 1.15;
  for (let y = Math.floor(notchTop); y <= notchBot; y++) {
    for (let x = Math.floor(cx - notchW); x <= cx + notchW; x++) {
      if (x < 0 || x >= W || y < 0 || y >= H) continue;
      pixels[y][x] = color;
    }
  }
}

function blank(W, H, color = BLACK) {
  return Array.from({ length: H }, () => Array.from({ length: W }, () => color));
}

// ── 5x7 dot-matrix font ─────────────────────────────────────────────────────
// Each glyph is 5 columns x 7 rows, encoded as 7 bytes (5 bits used per byte).
const FONT_5X7 = {
  A: [0x0e, 0x11, 0x11, 0x1f, 0x11, 0x11, 0x11],
  D: [0x1e, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1e],
  O: [0x0e, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0e],
  M: [0x11, 0x1b, 0x15, 0x15, 0x11, 0x11, 0x11],
  N: [0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11],
  I: [0x0e, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0e],
};

function drawDotText(pixels, W, H, text, centerX, centerY, scale, color) {
  const glyphW = 5 * scale;
  const glyphH = 7 * scale;
  const gap = scale * 2;
  const totalW = text.length * glyphW + (text.length - 1) * gap;
  let x0 = Math.round(centerX - totalW / 2);
  const y0 = Math.round(centerY - glyphH / 2);

  for (const ch of text) {
    const glyph = FONT_5X7[ch];
    if (glyph) {
      for (let row = 0; row < 7; row++) {
        for (let col = 0; col < 5; col++) {
          if (glyph[row] & (1 << (4 - col))) {
            for (let sy = 0; sy < scale; sy++) {
              for (let sx = 0; sx < scale; sx++) {
                const px = x0 + col * scale + sx;
                const py = y0 + row * scale + sy;
                if (px >= 0 && px < W && py >= 0 && py < H) {
                  pixels[py][px] = color;
                }
              }
            }
          }
        }
      }
    }
    x0 += glyphW + gap;
  }
}

// ── 1. Welcome / finish side panel (164x314) ────────────────────────────────
{
  const W = 164, H = 314;
  const px = blank(W, H);

  // Dot-matrix field (Nothing Glyph interface pattern)
  drawDotGrid(px, W, H, 12, 1, DOT_DIM);

  // Brighter dot ring around the logo (focus accent)
  const cx = W / 2, cy = H / 2 - 36;
  for (let a = 0; a < 360; a += 15) {
    const rad = (a * Math.PI) / 180;
    const rx = cx + Math.cos(rad) * 62;
    const ry = cy + Math.sin(rad) * 62;
    for (let dy = -1; dy <= 1; dy++) {
      for (let dx = -1; dx <= 1; dx++) {
        const x = Math.round(rx + dx), y = Math.round(ry + dy);
        if (x >= 0 && x < W && y >= 0 && y < H && dx * dx + dy * dy <= 1) {
          px[y][x] = DOT_MID;
        }
      }
    }
  }

  // adOmnia mark
  drawAdOmniaMark(px, W, H, cx, cy, 36, WHITE);

  // Hairline separator above the wordmark area
  for (let x = 24; x < W - 24; x++) px[H - 52][x] = BORDER;

  // Dot-matrix "adOmnia" wordmark (5x7 dot font, scaled 2x)
  drawDotText(px, W, H, 'ADOMNIA', W / 2, H - 36, 2, WHITE);

  // Version placeholder dots (the NSIS script overlays the real version as text)
  drawDotGrid(px, W, 20, 6, 1, DOT_DIM);
  // Re-draw bottom strip cleanly
  for (let y = H - 20; y < H; y++) {
    for (let x = 0; x < W; x++) px[y][x] = BLACK;
  }
  drawDotGrid(px, W, H, 12, 1, DOT_DIM);
  // Re-draw logo and wordmark after the grid refresh
  drawAdOmniaMark(px, W, H, cx, cy, 36, WHITE);
  for (let x = 24; x < W - 24; x++) px[H - 52][x] = BORDER;
  drawDotText(px, W, H, 'ADOMNIA', W / 2, H - 36, 2, WHITE);

  writeBmp(join(OUT, 'welcome.bmp'), W, H, px);
  console.log('  welcome.bmp  164x314');
}

// ── 2. Header strip (150x57) ────────────────────────────────────────────────
{
  const W = 150, H = 57;
  const px = blank(W, H);
  drawDotGrid(px, W, H, 8, 1, DOT_DIM);
  drawAdOmniaMark(px, W, H, 26, H / 2, 16, WHITE);
  // Wordmark
  drawDotText(px, W, H, 'ADOMNIA', 88, H / 2, 1, WHITE);
  // Bottom hairline
  for (let x = 0; x < W; x++) px[H - 1][x] = BORDER;
  writeBmp(join(OUT, 'header.bmp'), W, H, px);
  console.log('  header.bmp   150x57');
}

// ── 3. Tileable dot pattern (32x32) ─────────────────────────────────────────
{
  const W = 32, H = 32;
  const px = blank(W, H);
  drawDotGrid(px, W, H, 8, 1, DOT_DIM);
  writeBmp(join(OUT, 'dots.bmp'), W, H, px);
  console.log('  dots.bmp     32x32');
}

console.log('Done. Assets in', OUT);
