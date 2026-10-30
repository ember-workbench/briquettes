// The served favicon is also the canonical, font-free artwork source.
import { Resvg } from '@resvg/resvg-js';
import { readFile, writeFile } from 'node:fs/promises';

const source = await readFile(new URL('../static/favicon.svg', import.meta.url), 'utf8');
const nativeSizes = new Map([
  ['../static/icons/apple-180.png', 180], ['../static/icons/apple-167.png', 167],
  ['../static/icons/app-192.png', 192], ['../static/icons/app-512.png', 512],
  ['../static/icons/maskable-512.png', 512],
]);
const previewSize = 512;
const masks = new Map([
  ['preview-circle.png', '<circle cx="256" cy="256" r="256"/>'],
  ['preview-rounded-square.png', '<rect width="512" height="512" rx="112"/>'],
]);
async function render(path, svg, size) {
  const png = new Resvg(svg, { fitTo: { mode: 'width', value: size }, font: { loadSystemFonts: false } }).render().asPng();
  const destination = new URL(path, import.meta.url);
  if (process.argv.includes('--check')) {
    if (!png.equals(await readFile(destination))) throw new Error(`Regenerate ${path}`);
  } else {
    await writeFile(destination, png);
  }
}
for (const [path, size] of nativeSizes) await render(path, source, size);
for (const [path, mask] of masks) {
  const clipped = source.replace('<title>', `<defs><clipPath id="crop">${mask}</clipPath></defs><g clip-path="url(#crop)"><title>`).replace('</svg>', '</g></svg>');
  await render(path, clipped, previewSize);
}
