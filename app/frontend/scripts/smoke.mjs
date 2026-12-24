// Loads the built window and popover over a fake /api: no console error, no
// request that leaves the Mac, and the layout that only a real browser can
// judge, with long names and many jobs. Run after `npm run build`.
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { chrome, serve } from './chrome.mjs';

const mac = (alias, more = {}) => ({ alias, user: 'jobs', address: `${alias}-mac.local`, default: alias === 'office', mode: 'working', lidClosed: true, onCharger: true, versionState: 'current', jobs: [], extensions: [], claudeInstalled: false, claudeSignedIn: false, ...more });
const stateOf = (macs) => ({ rev: 1, now: new Date().toISOString(), offline: false, app: { version: '0.0.0', update: { state: 'current' }, settings: { autoUpdate: true, openAtLogin: true, notify: true, notifyBlocked: false } }, macs, claude: { desktop: 'off', code: 'off', config: '{}' }, show: { id: 0, view: 'mac' } });
const job = (name, command, project, state) => ({ name, command, project, state, exitCode: 0, started: new Date(Date.now() - 600000).toISOString(), ...(state === 'running' ? {} : { ended: new Date().toISOString() }) });

const project = 'my_extremely_long_project_folder_name_without_any_spaces_at_all_in_it';
const command = `curl https://example.com/${'a'.repeat(240)}`;
const long = stateOf([mac('office', { jobs: [job('r', command, project, 'running')] })]);
const many = stateOf([mac('office', { jobs: Array.from({ length: 200 }, (_, i) => job(`n${i}`, i ? `npm test -- ${i}` : command, project, 'succeeded')) })]);
const three = stateOf([mac('office'), mac('studio'), mac('bedroom')]);

const broken = stateOf([mac('office', { extensions: [{ name: 'orbstack', title: 'OrbStack', description: '', own: false, state: 'stopped' }] })]);

let state = stateOf([mac('office')]);
const work = mkdtempSync(join(tmpdir(), 'tentacles-smoke-'));
const { server, base } = await serve(resolve(import.meta.dirname, '../dist'), (url, res) => {
  const send = (status, body) => res.writeHead(status, { 'content-type': 'application/json' }).end(JSON.stringify(body));
  // The second read of the state waits, as the app's does.
  if (url.searchParams.get('since') === '1') return;
  if (url.pathname === '/api/pause') return send(400, { code: 'connection', message: 'x' });
  send(200, url.pathname === '/api/state' ? state : url.pathname === '/api/output' ? { text: 'PASS' } : {});
});
let browser;
let failed = false;
const check = (ok, what) => {
  if (!ok) failed = true;
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${what}`);
};
const wait = () => new Promise((r) => setTimeout(r, 400));
try {
  browser = await chrome(work);
  const { open, value } = browser;
  let visit = 0;
  const load = async (page, next) => {
    state = next;
    const [width, height] = page === 'index' ? [1180, 840] : [400, 640];
    await open(`${base}/${page}.html?${++visit}`, width, height, "document.body.textContent.includes('office') && document.fonts.status === 'loaded'");
    await wait();
  };
  const press = async (text) => {
    await value(`[...document.querySelectorAll('button')].find((b) => b.textContent === ${JSON.stringify(text)}).click()`);
    await wait();
  };

  for (const page of ['index', 'popover']) {
    await load(page, state);
    const away = browser.requests.filter((u) => !u.startsWith(base) && !u.startsWith('data:') && u !== 'about:blank');
    console.log(`${page}.html: ${browser.errors.length} console errors, ${away.length} requests that leave the Mac`);
    if (browser.errors.length || away.length) { failed = true; console.log(browser.errors, away); }
  }

  await load('popover', three);
  await press('Pause for 1 hour');
  check(await value("!!document.querySelector('.pop-notice')"), 'popover: the error of an action stays on screen with 3 Macs');

  await load('popover', broken);
  check(await value("document.querySelector('.pop-broken button').getClientRects()[0].height < 24"), 'popover: "Start again" stays on one line');

  await load('popover', long);
  check(await value("(() => { const t = document.querySelector('.pop-job > div'); return [...t.children].every((c) => c.classList.contains('pop-cmd') || c.scrollWidth <= t.clientWidth) })()"), 'popover: a long project name stays out of Cancel and Output');

  await load('index', long);
  await press('Jobs');
  check(await value("(() => { const t = document.querySelector('.jobs-table'); return t.scrollWidth <= t.clientWidth + 1 })()"), 'window: a long command leaves the table as wide as its card');
  check(await value('document.documentElement.scrollWidth <= innerWidth'), 'window: long names do not scroll the page sideways');
  const shares = await value("(() => { const t = document.querySelector('.jobs-table table'); return [...t.querySelectorAll('thead th')].map((h) => Math.round(100 * h.offsetWidth / t.offsetWidth)) })()");
  check(shares[1] >= 14 && shares[2] >= 20 && shares[3] >= 11, `window: a long command leaves the other columns their room (${shares.join(' / ')} %)`);

  await load('index', many);
  await press('Jobs');
  const top = await value("Math.round(document.querySelector('.job-log').getBoundingClientRect().top)");
  check(top < 840, `window: with 200 jobs the output starts at ${top} px of 840`);
} finally {
  await browser?.close();
  server.closeAllConnections();
  server.close();
  rmSync(work, { recursive: true, force: true, maxRetries: 5 });
}
process.exit(failed ? 1 : 0);
