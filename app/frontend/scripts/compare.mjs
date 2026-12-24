// Draws each board of the design and each scene of the app in headless Chrome,
// and writes them side by side with the share of pixels that differ.
//   node scripts/compare.mjs <output folder> [board ...]
// DESIGN names the design folder, ~/tentacles-design by default.
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { homedir, tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import react from '@vitejs/plugin-react';
import { build } from 'vite';
import { chrome, serve } from './chrome.mjs';
import { boards, designScript } from './design.mjs';
import { compare, decode, encode } from './png.mjs';

// Boards that differ from the design on purpose, and why.
const newJob = 'New job is enabled while a job runs; the board draws it disabled';
const intended = Object.fromEntries([
  'Overview', 'Jobs', 'Extensions', 'Settings', 'WinMaintenance', 'WinCancel', 'WinCancelling', 'WinRemove', 'WinNotify',
  'WinExtPassword', 'WinExtWrong', 'WinExtInstalling', 'WinExtFail', 'WinExtChecking', 'WinExtCreate', 'WinExtBadName', 'WinExtCreated',
  'WinUpChecking', 'WinUpNew', 'WinUpDown', 'WinUpFail', 'WinMacUpdating', 'WinMacUpFail',
].map((name) => [name, newJob]));

const [out, ...only] = process.argv.slice(2);
if (!out) throw new Error('usage: compare.mjs <output folder> [board ...]');
const design = process.env.DESIGN ?? join(homedir(), 'tentacles-design');
const root = resolve(import.meta.dirname, '..');
const work = mkdtempSync(join(tmpdir(), 'tentacles-compare-'));
const site = join(work, 'site');
let browser, web;
try {
  await build({
    configFile: false, root, base: './', plugins: [react()], logLevel: 'error', publicDir: false,
    build: { outDir: site, chunkSizeWarningLimit: 4000, rollupOptions: { input: [join(root, 'scenes.html'), join(root, 'fonts.html')] } },
  });
  const script = designScript(design) + `
const host = document.getElementById('host');
mount(new URLSearchParams(location.search).get('name'), {}, host);
setTimeout(async () => { await document.fonts.ready; setTimeout(() => (window.ready = true), 50); }, 50);`;
  const fonts = readFileSync(join(site, 'fonts.html'), 'utf8');
  writeFileSync(join(site, 'design.html'), fonts.replace('<body></body>', () => `<body style="margin:0"><div id="host"></div><script type="module">${script.replaceAll('</script', '<\\/script')}</script></body>`));

  web = await serve(site);
  browser = await chrome(work);
  mkdirSync(out, { recursive: true });
  const table = [];
  for (const b of boards(design).filter((b) => !only.length || only.includes(b.name))) {
    const picture = async (page) => {
      await browser.open(`${web.base}/${page}.html?name=${b.name}`, b.width, b.height, 'window.ready');
      return decode(await browser.shot());
    };
    const { percent, image } = compare(await picture('design'), await picture('scenes'));
    writeFileSync(join(out, `${b.name}.png`), encode(image));
    table.push([b.name, percent]);
  }
  table.sort((a, b) => b[1] - a[1]);
  const text = ['| board | pixels that differ | intended |', '|---|---|---|', ...table.map(([n, p]) => `| ${n} | ${p.toFixed(2)} % | ${intended[n] ?? ''} |`)].join('\n') + '\n';
  writeFileSync(join(out, only.length ? `diff-${only[0]}.md` : 'diff.md'), text);
  console.log(text);
  console.log(`${table.length} boards, ${table.filter(([, p]) => p > 2).length} over 2 %`);
  if (browser.errors.length) console.log('errors:', [...new Set(browser.errors)]);
} finally {
  await browser?.close();
  web?.server.close();
  rmSync(work, { recursive: true, force: true, maxRetries: 5 });
}
