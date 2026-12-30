// Software that a power cut stopped, and ending maintenance on a lid that
// turns out to be open.
import type { Page } from '@playwright/test';
import { expect, test, type Stack } from '../fixtures';
import { Guard } from '../guardrails';
import type { PopoverScreen } from '../catalog/popover';
import type { WindowScreen } from '../catalog/window';

const office = 'office-mac.local';

/** The software of the extension is no longer running there, as after a cut. */
const cut = (stack: Stack) => stack.changeMac(office, (m) => { m.report.stopped = ['orbstack']; });
const stillStopped = (stack: Stack) => stack.fakeMac(office).report.stopped as string[];

/** Every check a screen asks for. */
function checksAskedBy(page: Page) {
  const names: string[] = [];
  page.context().on('request', (r) => {
    if (r.url().endsWith('/api/checkExtensions')) names.push(r.postDataJSON().name);
  });
  return names;
}

/** The popover and the three places that offer to start it, all saying so. */
async function seeStopped(win: WindowScreen, p: PopoverScreen) {
  await win.open();
  await p.open();
  await expect(p.text('OrbStack is not running. Jobs that need it will fail.')).toBeVisible();
  await expect(win.says('OrbStack is not running on office')).toBeVisible();
}

const places: [string, (win: WindowScreen, p: PopoverScreen) => Promise<void>][] = [
  ['the popover', (_win, p) => p.press('Start again')],
  ['Overview', (win) => win.press('Start again')],
  ['Extensions', (win) => win.press('Start again, OrbStack')],
];

test.describe('J11 software a power cut stopped', () => {
  for (const [i, [place, start]] of places.entries()) {
    test(`shows everywhere, is not started by looking, and starts from ${place}`, async ({ win, page, popover: p, stack, shot }) => {
      const asked = checksAskedBy(page);
      cut(stack);
      await seeStopped(win, p);
      await shot(`${i}-1-overview`);
      await shot(`${i}-2-popover`, p.page);

      await win.openTab('Extensions');
      await expect(win.row('OrbStack')).toContainText('Stopped');
      await expect(win.button('Start again, OrbStack')).toBeEnabled();
      await shot(`${i}-3-extensions`);
      // A check would start it: opening the tab asks for none.
      await page.waitForTimeout(3000);
      expect(asked).not.toContain('orbstack');
      expect(stillStopped(stack)).toEqual(['orbstack']);

      if (place === 'Overview') await win.openTab('Overview');
      await start(win, p);
      await expect.poll(() => stillStopped(stack)).toEqual([]);
      expect(asked.filter((n) => n === 'orbstack')).toHaveLength(1);
      await expect(p.text(/OrbStack is not running/)).toHaveCount(0);
      await win.openTab('Extensions');
      await expect(win.row('OrbStack')).toContainText('Works');
      await win.openTab('Overview');
      await expect(win.says(/is not running/)).toHaveCount(0);
      await shot(`${i}-4-started`);
    });
  }

  test('a start that fails says so and shows its log', async ({ win, popover: p, stack, shot }) => {
    cut(stack);
    stack.changeMac(office, (m) => { m.software = { orbstack: 'the container engine did not start' }; });
    await seeStopped(win, p);
    await expect.poll(() => stack.log()).toContain('notification: OrbStack stopped on office');
    await win.press('Start again');
    await win.openTab('Extensions');
    await expect(win.main().getByText('the container engine did not start')).toBeVisible();
    await expect(win.row('OrbStack')).toContainText('Stopped');
    await expect(win.button('Start again, OrbStack')).toBeEnabled();
    await shot('5-start-failed');
    // It is still so once the Mac has reported again, which it does every 5 s.
    await win.page.waitForTimeout(12_000);
    await shot('6-after-the-next-report');
    await expect(win.row('OrbStack')).toContainText('Stopped', { timeout: 1000 });
    await expect(win.main().getByText('the container engine did not start')).toBeVisible({ timeout: 1000 });
    expect(stillStopped(stack)).toEqual(['orbstack']);
  });

  test('every screen of it is clean', async ({ win, page, popover: p, stack }) => {
    const guard = new Guard();
    cut(stack);
    await seeStopped(win, p);
    await guard.check(p.page, 'popover, stopped software');
    await guard.check(page, 'overview, stopped software');
    await win.openTab('Extensions');
    await expect(win.button('Start again, OrbStack')).toBeVisible();
    await guard.check(page, 'extensions, stopped software');
    await page.setViewportSize({ width: 820, height: 560 });
    await guard.check(page, 'extensions, stopped software');
    await win.openTab('Overview');
    await guard.check(page, 'overview, stopped software');
    expect(guard.found, guard.found.join('\n')).toEqual([]);
  });
});

/** Keeps a page on the state it has, as one that has not heard the news yet. */
async function stale(page: Page) {
  let held: Promise<void> | undefined;
  let release = () => {};
  await page.route('**/api/state?**', async (route) => {
    const response = await route.fetch();
    await held;
    await route.fulfill({ response });
  });
  return {
    freeze: () => { held = new Promise<void>((done) => { release = done; }); },
    thaw: () => { release(); held = undefined; },
  };
}

const openLid = (stack: Stack) => stack.changeMac(office, (m) => { m.report.status.lid_closed = false; });
const mode = (stack: Stack) => stack.fakeMac(office).report.status.mode;
const resumeFrom = (page: Page) => page.waitForRequest((r) => r.url().endsWith('/api/resume')).then((r) => r.postDataJSON());

test.describe('J12 ending maintenance on a lid that is open by then', () => {
  test('the window asks, "Not now" changes nothing and only the yes ends it', async ({ win, page, stack, shot }) => {
    const screen = await stale(page);
    await win.open();
    await win.press('Pause for 1 hour');
    await expect(win.button('End maintenance')).toBeVisible();
    screen.freeze();
    openLid(stack);

    let sent = resumeFrom(page);
    await win.press('End maintenance');
    expect((await sent).confirmed, 'sent without a yes').toBeUndefined();
    await expect(win.dialog('End maintenance now?')).toContainText('The lid of office is open.');
    await shot('1-window-asks');
    expect(mode(stack)).toBe('maintenance');
    await win.answer('Not now');
    await expect(win.dialog()).toHaveCount(0);
    expect(mode(stack)).toBe('maintenance');

    await win.press('End maintenance');
    await expect(win.dialog('End maintenance now?')).toBeVisible();
    sent = resumeFrom(page);
    await win.answer('End maintenance');
    expect((await sent).confirmed).toBe(true);
    await expect.poll(() => mode(stack)).toBe('stopped');
    screen.thaw();
    await expect(win.mac('office')).toHaveAccessibleName(win.macIs('office', 'Stopped'));
    await shot('2-window-ended');
    await page.unrouteAll({ behavior: 'ignoreErrors' });
  });

  test('the popover asks, "Not now" changes nothing and only the yes ends it', async ({ popover: p, stack, shot }) => {
    const screen = await stale(p.page);
    await p.open();
    await p.press('Pause for 1 hour');
    await expect(p.button('End maintenance')).toBeVisible();
    screen.freeze();
    openLid(stack);
    const question = p.text(/Its lid is open. Ending maintenance closes the session of the user jobs there/);

    let sent = resumeFrom(p.page);
    await p.press('End maintenance');
    expect((await sent).confirmed, 'sent without a yes').toBeUndefined();
    await expect(question).toBeVisible();
    await shot('3-popover-asks', p.page);
    expect(mode(stack)).toBe('maintenance');
    await p.press('Not now');
    await expect(question).toHaveCount(0);
    expect(mode(stack)).toBe('maintenance');

    await p.press('End maintenance');
    await expect(question).toBeVisible();
    sent = resumeFrom(p.page);
    await p.press('End it');
    expect((await sent).confirmed).toBe(true);
    await expect.poll(() => mode(stack)).toBe('stopped');
    screen.thaw();
    await expect(p.text(/^Lid open\. Its owner may be using it\./)).toBeVisible();
    await expect(p.button('End maintenance')).toHaveCount(0);
    await p.page.unrouteAll({ behavior: 'ignoreErrors' });
  });
});

test.describe('J13 a pause and stopped software at once', () => {
  test('both banners show, the mode first', async ({ win, popover: p, stack, shot }) => {
    await win.open();
    await win.press('Pause for 1 hour');
    await expect(win.button('End maintenance')).toBeVisible();
    cut(stack);
    const banners = win.main().getByRole('status');
    await expect(banners).toHaveText([/^Maintenance until \d\d:\d\d/, /^OrbStack is not running on office/], { timeout: 30_000 });
    await shot('1-both-banners');
    await p.open();
    await expect(p.title('office')).toBeVisible();
    await expect(p.text(/^Maintenance$/)).toBeVisible();
    await expect(p.text(/^Guard paused until \d\d:\d\d\. /)).toBeVisible();
    await expect(p.text('OrbStack is not running. Jobs that need it will fail.')).toBeVisible();
    await shot('2-popover', p.page);
  });
});
