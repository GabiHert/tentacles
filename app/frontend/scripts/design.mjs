// Reads the design folder: the boards of the canvas, and a script that can
// mount one of them in a page.
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

// Icons and notifications are drawn by macOS, not by the app.
const native = ['Icons', 'Notifications'];

export function boards(dir) {
  const canvas = JSON.parse(readFileSync(join(dir, 'project/canvas.json'), 'utf8'));
  return Object.entries(canvas.boards)
    .map(([file, b]) => ({ name: file.replace('.dc.html', ''), width: b.w, height: b.h }))
    .filter((b) => !native.includes(b.name));
}

export function designScript(dir) {
  const files = {};
  for (const f of readdirSync(join(dir, 'project'))) {
    if (f.endsWith('.dc.html')) files[f.replace('.dc.html', '')] = readFileSync(join(dir, 'project', f), 'utf8');
  }
  const json = JSON.stringify(files).replaceAll('</', '<\\/');
  return readFileSync(join(dir, 'view/render.js'), 'utf8').replace('FILES', () => json);
}
