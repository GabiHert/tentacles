// Every test gets its own home folder and its own dev server on a free port.
// Only that server is stopped, and only that folder is deleted.
import { spawn, type ChildProcess } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { test as base, expect, type Page } from '@playwright/test';
import { PopoverScreen } from './catalog/popover';
import { WindowScreen } from './catalog/window';

const dist = process.env.TENTACLES_DIST ?? resolve(import.meta.dirname, '../dist');

export class Stack {
  private constructor(readonly home: string, readonly url: string, private server: ChildProcess, readonly log: () => string) {}

  static async start(seededQueue = false, appFile?: object): Promise<Stack> {
    const home = mkdtempSync(join(tmpdir(), 'tentacles-e2e-home-'));
    if (appFile) {
      mkdirSync(join(home, '.config', 'tentacles'), { recursive: true });
      writeFileSync(join(home, '.config', 'tentacles', 'app.json'), JSON.stringify(appFile));
    }
    const server = spawn(process.env.TENTACLES_DEVSERVER!, ['-port', '0', '-dist', dist], {
      env: { PATH: '/usr/bin:/bin:/usr/sbin:/sbin', HOME: home, TENTACLES_HOME: home, TMPDIR: tmpdir(), TENTACLES_FAKEMAC_RECORD: '1' },
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    let said = '';
    const url = await new Promise<string>((done, failed) => {
      const late = setTimeout(() => failed(new Error(`the dev server did not start: ${said}`)), 20_000);
      const listen = (chunk: Buffer) => {
        said += chunk;
        const found = said.match(/window\s+(http:\/\/127\.0\.0\.1:\d+)\//);
        if (found) {
          clearTimeout(late);
          done(found[1]!);
        }
      };
      server.stdout!.on('data', listen);
      server.stderr!.on('data', listen);
      server.on('exit', (code) => failed(new Error(`the dev server ended with ${code}: ${said}`)));
    });
    const stack = new Stack(home, url, server, () => said);
    if (!seededQueue) await stack.clearQueue();
    return stack;
  }

  /**
   * The seeded office is full: two jobs run and one waits. The journeys start
   * from an idle Mac and send the jobs they need.
   */
  private async clearQueue() {
    this.changeMac('office-mac.local', (m) => {
      m.report.jobs = m.report.jobs.filter((j: { state: string }) => !['running', 'paused', 'waiting'].includes(j.state));
      delete m.live;
    });
    // Answers once a report asked for after this has arrived.
    await this.call('refresh', { mac: 'office' });
  }

  async stop() {
    if (this.server.exitCode === null) {
      const gone = new Promise((done) => this.server.once('exit', done));
      this.server.kill('SIGTERM');
      await gone;
    }
    if (this.home.startsWith(join(tmpdir(), 'tentacles-e2e-home-'))) rmSync(this.home, { recursive: true, force: true });
  }

  /** How long a job started from now on takes on the fake Macs. */
  jobsTake(seconds: number) {
    writeFileSync(join(this.home, 'fakemac', 'job-time'), String(seconds * 1e9));
  }

  /** What a fake Mac holds. */
  fakeMac(address: string) {
    return JSON.parse(readFileSync(join(this.home, 'fakemac', 'macs', `${address}.json`), 'utf8'));
  }

  /** Puts a fake Mac into another condition: down, too old, its key changed. */
  changeMac(address: string, change: (mac: any) => void) {
    const mac = this.fakeMac(address);
    change(mac);
    const file = join(this.home, 'fakemac', 'macs', `${address}.json`);
    writeFileSync(`${file}.e2e`, JSON.stringify(mac));
    renameSync(`${file}.e2e`, file);
  }

  path(...parts: string[]) {
    return join(this.home, ...parts);
  }

  read(...parts: string[]) {
    return readFileSync(this.path(...parts), 'utf8');
  }

  has(...parts: string[]) {
    return existsSync(this.path(...parts));
  }

  /** An action as another caller would send it, such as Claude. */
  async call(action: string, input: object) {
    const answer = await fetch(`${this.url}/api/${action}`, { method: 'POST', body: JSON.stringify(input) });
    return { status: answer.status, body: await answer.json() };
  }
}

/** Errors a page wrote to its console, without Chrome's line for a refused action. */
export function watchConsole(page: Page, into: string[]) {
  page.on('pageerror', (e) => into.push(`page error: ${e.message}`));
  page.on('console', (m) => {
    if (m.type() !== 'error') return;
    // Chrome logs every 4xx and 5xx answer by itself. An action that is
    // refused on purpose, such as a wrong password, answers that way.
    if (m.text().startsWith('Failed to load resource') && m.location().url.includes('/api/')) return;
    into.push(`console: ${m.text()} (${m.location().url})`);
  });
}

interface Fixtures {
  /** Keeps the three live jobs the dev server seeds on office. */
  seededQueue: boolean;
  /** What app.json holds when the app starts. */
  appFile: object | undefined;
  stack: Stack;
  consoleErrors: string[];
  win: WindowScreen;
  popover: PopoverScreen;
  /** A step that matters, in light and dark, kept when E2E_SHOTS names a folder. */
  shot: (name: string, page?: Page) => Promise<void>;
}

export const test = base.extend<Fixtures>({
  seededQueue: [false, { option: true }],
  appFile: [undefined, { option: true }],
  stack: async ({ seededQueue, appFile }, use) => {
    const stack = await Stack.start(seededQueue, appFile);
    await use(stack);
    await stack.stop();
  },
  consoleErrors: [async ({ context }, use) => {
    const errors: string[] = [];
    context.on('page', (p) => watchConsole(p, errors));
    await use(errors);
    expect(errors, 'no console error').toEqual([]);
  }, { auto: true }],
  // The server stops after the page is closed, or its last poll would fail.
  page: async ({ context, stack: _stack, consoleErrors: _errors }, use) => {
    const page = await context.newPage();
    await use(page);
    await page.close();
  },
  win: async ({ page, stack }, use) => {
    await use(new WindowScreen(page, stack.url));
  },
  popover: async ({ context, stack }, use) => {
    const page = await context.newPage();
    await page.setViewportSize({ width: 400, height: 640 });
    await use(new PopoverScreen(page, stack.url));
    await page.close();
  },
  shot: async ({ page }, use, info) => {
    const folder = process.env.E2E_SHOTS;
    await use(async (name, of = page) => {
      if (!folder) return;
      mkdirSync(folder, { recursive: true });
      const file = join(folder, `${info.titlePath[1]!.split(' ')[0]}-${name}`);
      for (const colorScheme of ['light', 'dark'] as const) {
        await of.emulateMedia({ colorScheme });
        await of.screenshot({ path: `${file}-${colorScheme}.png`, animations: 'disabled' });
      }
      await of.emulateMedia({ colorScheme: null });
    });
  },
});

export { expect };
