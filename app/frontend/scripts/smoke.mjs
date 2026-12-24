// Loads the built window and popover over a fake /api: no console error, and
// no request that leaves the Mac. Run after `npm run build`.
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { chrome, serve } from './chrome.mjs';

const mac = { alias: 'office', user: 'jobs', address: 'office-mac.local', default: true, mode: 'working', lidClosed: true, onCharger: true, versionState: 'current', jobs: [], extensions: [], claudeInstalled: false, claudeSignedIn: false };
const state = { rev: 1, now: new Date().toISOString(), offline: false, app: { version: '0.0.0', update: { state: 'current' }, settings: { autoUpdate: true, openAtLogin: true, notify: true, notifyBlocked: false } }, macs: [mac], claude: { desktop: 'off', code: 'off', config: '{}' }, show: { id: 0, view: 'mac' } };

const work = mkdtempSync(join(tmpdir(), 'tentacles-smoke-'));
const { server, base } = await serve(resolve(import.meta.dirname, '../dist'), (url, res) => {
  const send = () => res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify(url.pathname === '/api/state' ? state : {}));
  // The second read of the state waits, as the app's does.
  if (url.searchParams.get('since') === '1') return;
  send();
});
let browser;
let failed = false;
try {
  browser = await chrome(work);
  for (const [page, width, height] of [['index', 1180, 840], ['popover', 400, 640]]) {
    await browser.open(`${base}/${page}.html`, width, height, "document.body.textContent.includes('office') && document.fonts.status === 'loaded'");
    const away = browser.requests.filter((u) => !u.startsWith(base) && !u.startsWith('data:') && u !== 'about:blank');
    console.log(`${page}.html: ${browser.errors.length} console errors, ${away.length} requests that leave the Mac`);
    if (browser.errors.length || away.length) { failed = true; console.log(browser.errors, away); }
  }
} finally {
  browser?.close();
  server.closeAllConnections();
  server.close();
  rmSync(work, { recursive: true, force: true, maxRetries: 5 });
}
process.exit(failed ? 1 : 0);
