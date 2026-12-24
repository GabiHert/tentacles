// Writes src/scenes/design-text.json: the words and accessible names of every
// board of the design, in document order. Run it again when the design changes.
//   node scripts/design-text.mjs <design folder>
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { JSDOM } from 'jsdom';
import { boards, designScript } from './design.mjs';

const dir = process.argv[2];
if (!dir) throw new Error('usage: design-text.mjs <design folder>');
const out = {};
for (const b of boards(dir)) {
  const dom = new JSDOM('<!doctype html><body><div id="host"></div></body>', { runScripts: 'outside-only' });
  const w = dom.window;
  w.setTimeout = () => 0;
  w.eval(designScript(dir) + `\nmount(${JSON.stringify(b.name)}, {}, document.getElementById('host'));window.errs = errs;`);
  if (w.errs.length) throw new Error(b.name + ': ' + w.errs.join(', '));
  const parts = [];
  const walk = (n) => {
    if (n.nodeType === 3) return parts.push(n.data);
    if (n.nodeType !== 1) return;
    if (n.getAttribute('aria-label')) parts.push(n.getAttribute('aria-label'));
    if (n.localName === 'input' && n.type !== 'checkbox') parts.push(n.getAttribute('value') ?? '');
    n.childNodes.forEach(walk);
  };
  walk(w.document.getElementById('host'));
  out[b.name] = parts.join(' ').replace(/\s+/g, ' ').trim();
  w.close();
}
writeFileSync(join(import.meta.dirname, '../src/scenes/design-text.json'), JSON.stringify(out, null, 1) + '\n');
console.log(Object.keys(out).length + ' boards');
