// Behaviour put right after the first click-through.
import type { Page } from '@playwright/test';
import { expect, test, type Stack } from '../fixtures';
import type { WindowScreen } from '../catalog/window';

const project = '~/Code/my-project';

/** How many times a page asked for this action. */
function counting(page: Page, action: string) {
  const asked = { times: 0 };
  page.on('request', (r) => {
    if (r.url().endsWith(`/api/${action}`)) asked.times++;
  });
  return asked;
}

/** Long enough for a second request, or for an error to be taken away. */
const settle = (page: Page) => page.waitForTimeout(1500);

/** Takes the setup of garage as far as the software, with its fake password. */
async function prepareGarage(win: WindowScreen) {
  await win.open();
  await win.addMac();
  await win.fill('Address', 'jobs@garage-mac.local');
  await win.fill('Name it', 'garage');
  await win.press('Connect');
  await win.fill('Password of the user jobs', 'jobs');
  await win.press('Trust and prepare');
}

const start = async (stack: Stack, command: string) =>
  expect((await stack.call('startJob', { mac: 'office', folder: project, command })).status).toBe(200);

test.describe('J9 corrections', () => {
  test('the popover drops "Cancel this job?" when the job ends, for good', async ({ popover: p, stack, shot }) => {
    stack.jobsTake(12);
    await p.open();
    await start(stack, 'npm test');
    await p.press('Cancel');
    const question = p.text('Cancel this job? Its output is kept.');
    await expect(question).toBeVisible();
    await expect(p.text(/^my-project, succeeded in/)).toBeVisible({ timeout: 30_000 });
    await expect(question).toHaveCount(0);
    await shot('1-job-ended', p.page);

    stack.jobsTake(120);
    await start(stack, 'npm run build');
    await expect(p.text(/^my-project, running for/)).toBeVisible();
    await shot('2-next-job', p.page);
    await expect(question).toHaveCount(0);
  });

  test('with two Macs a failed action shows its message and keeps it', async ({ popover: p, stack, shot }) => {
    expect((await stack.call('removeMac', { mac: 'bedroom' })).status).toBe(200);
    // The app gives the popover the height it asks for.
    p.page.on('request', (r) => {
      if (r.url().endsWith('/api/popoverHeight')) void p.page.setViewportSize({ width: 400, height: r.postDataJSON().height });
    });
    await p.open();
    await expect(p.summary('1 of 2 Macs working')).toBeVisible();
    await expect(p.button('Pause for 1 hour')).toBeVisible();
    stack.changeMac('office-mac.local', (m) => { m.down = true; });
    await p.press('Pause for 1 hour');
    await settle(p.page);
    await shot('3-failed-action', p.page);
    await expect(p.text('The connection to office dropped. Try again.')).toBeInViewport();
  });

  test('"Finish without it" waits until nothing is installing', async ({ win, stack, shot }) => {
    await prepareGarage(win);
    await expect(win.heading('Add software, if your jobs need it')).toBeVisible({ timeout: 30_000 });
    // The disk limit goes first and fails; OrbStack takes a while after it.
    stack.changeMac('garage-mac.local', (m) => {
      m.software = { 'disk-limit': 'the disk is full' };
      m.delay_ms = 4000;
    });
    await win.press('Install and finish');
    await expect(win.steps().filter({ hasText: 'Disk limit' })).toContainText('Failed', { timeout: 30_000 });
    await expect(win.steps().filter({ hasText: 'OrbStack' })).toContainText('Working on it');
    await shot('4-one-failed-one-working');
    expect(await win.button('Finish without it').count(), 'offered while OrbStack installs').toBe(0);
    await expect(win.button('Finish without it')).toBeVisible({ timeout: 30_000 });
  });

  test('two quick clicks on "Try again" for a silent Mac ask once', async ({ win, page }) => {
    await win.open();
    await win.pickMac('bedroom');
    await expect(win.button('Try again')).toBeVisible();
    const asked = counting(page, 'refresh');
    await win.button('Try again').dblclick();
    await settle(page);
    expect(asked.times).toBe(1);
  });

  test('two quick clicks on "Try again" in the setup prepare once', async ({ win, page, stack, shot }) => {
    stack.changeMac('garage-mac.local', (m) => { m.fail = { prepare: 'the disk is full' }; m.delay_ms = 1000; });
    await prepareGarage(win);
    await expect(win.button('Try again')).toBeVisible({ timeout: 30_000 });
    const asked = counting(page, 'setupPrepare');
    await win.button('Try again').dblclick();
    await settle(page);
    await shot('5-tried-again');
    expect(asked.times).toBe(1);
    await expect(win.text('That is already under way.')).toHaveCount(0);
  });

  test('two quick clicks on "Restart Claude" restart once', async ({ win, page }) => {
    await win.open();
    await win.claudePage();
    await win.row('Claude Desktop').getByRole('button', { name: 'Connect', exact: true }).click();
    await win.answer('Connect');
    await expect(win.button('Restart Claude')).toBeVisible();
    const asked = counting(page, 'restartDesktop');
    await win.button('Restart Claude').dblclick();
    await settle(page);
    expect(asked.times).toBe(1);
  });

  test('a Mac that is removed closes its open dialog', async ({ win, stack, shot }) => {
    await win.open();
    await win.press('New job');
    await expect(win.dialog('New job on office')).toBeVisible();
    expect((await stack.call('removeMac', { mac: 'office' })).status).toBe(200);
    await expect(win.mac('office')).toHaveCount(0);
    await shot('6-removed-under-a-dialog');
    await expect(win.dialog()).toHaveCount(0);
  });
});
