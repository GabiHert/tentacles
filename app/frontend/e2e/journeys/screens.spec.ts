// Walks every screen and checks each. Console errors are checked by the
// fixture, as in every journey.
import { expect, test, type Stack } from '../fixtures';
import { Guard } from '../guardrails';

const project = '~/Code/my-project';

/** The modes the seeded Macs do not show: the word in the side bar, and what the popover says. */
const conditions: [string, string, RegExp, (mac: any) => void][] = [
  ['unprotected', 'Unprotected', /^Unprotected$/, (m) => { m.report.status = null; }],
  ['needs update', 'Needs update', /^Needs update$/, (m) => { m.too_old = true; }],
  ['key changed', 'Key changed', /^Key changed$/, (m) => { m.too_old = false; m.key_changed = true; }],
  ['charger out', 'Stopped', /^Charger disconnected\. /, (m) => {
    m.key_changed = false;
    Object.assign(m.report.status ??= {}, { mode: 'stopped', lid_closed: true, on_ac: false });
  }],
];

function report(guard: Guard) {
  test.info().annotations.push({ type: 'screens checked', description: String(guard.seen.length) });
  console.log(`screens checked: ${guard.seen.length}, findings: ${guard.found.length}, moderate notes: ${guard.notes.length}`);
  for (const note of guard.notes) console.log(`note ${note}`);
  expect(guard.found, guard.found.join('\n')).toEqual([]);
}

async function popover(p: import('../catalog/popover').PopoverScreen, stack: Stack, guard: Guard) {
  const check = (name: string) => guard.check(p.page, `popover ${name}`);
  await p.open();
  await expect(p.title('office')).toBeVisible();
  await check('office open');
  await p.pick('bedroom');
  await expect(p.button('Try again')).toBeVisible();
  await check('no answer');
  await p.pick('studio');
  await check('stopped, lid open');
  await p.press('Pause for 1 hour');
  await expect(p.text(/^Maintenance$/)).toBeVisible();
  await check('maintenance');
  await p.press('End maintenance');
  await check('asks to end maintenance');
  await p.press('Not now');
  stack.jobsTake(120);
  expect((await stack.call('startJob', { mac: 'office', folder: project, command: 'npm test' })).status).toBe(200);
  await p.pick('office');
  await expect(p.arm('npm test')).toBeVisible();
  await check('running job');
  await p.choose('npm test');
  await check('chosen job');
  await p.action('npm test', 'Cancel').click();
  await expect(p.button('Keep running')).toBeVisible();
  await check('asks to cancel');
  await p.press('Keep running');
  for (const [name, , said, change] of conditions) {
    stack.changeMac('office-mac.local', change);
    await expect(p.text(said)).toBeVisible({ timeout: 30_000 });
    await check(name);
  }
  for (const mac of ['office', 'studio', 'bedroom']) expect((await stack.call('removeMac', { mac })).status).toBe(200);
  await expect(p.button('Add a Mac')).toBeVisible();
  await expect(p.heading('No Macs yet')).toBeVisible();
  await check('empty');
}

test.describe('J8 every screen', () => {
  // Every screen is checked twice, in light and in dark.
  test.describe.configure({ timeout: 360_000 });

  for (const height of [640, 420]) {
    test(`popover, ${height} high`, async ({ popover: p, stack }) => {
      const guard = new Guard();
      await p.page.setViewportSize({ width: 400, height });
      await popover(p, stack, guard);
      report(guard);
    });
  }

  for (const [width, height] of [[1180, 840], [820, 560]] as const) {
    test.describe(`window ${width}x${height}`, () => {
      test.use({ viewport: { width, height } });

      test('Macs, tabs and their dialogs', async ({ win, page, stack }) => {
        const guard = new Guard();
        const check = (name: string) => guard.check(page, name);
        const dialog = async (name: string, cancel = 'Cancel') => {
          await expect(win.dialog()).toBeVisible();
          await check(`dialog ${name}`);
          await win.answer(cancel);
          await expect(win.dialog()).toHaveCount(0);
        };
        await win.open();
        await expect(win.title('office')).toBeVisible();
        await check('office overview');
        await win.numbers().click();
        await expect(win.chart('CPU')).toBeVisible();
        await check('office overview, more numbers');
        await win.numbers().click();
        await win.press('New job');
        await dialog('new job');
        await win.openTab('Jobs');
        await check('office jobs');
        await win.press('Bring files back');
        await dialog('bring files back');
        await win.press('Clean finished jobs');
        await dialog('clean');
        await win.openTab('Extensions');
        await expect(win.row('OrbStack')).toContainText('Works');
        await check('office extensions');
        await win.press('Install, Disk limit');
        await dialog('password');
        await win.press('Create');
        await dialog('create extension');
        await win.openTab('Settings');
        await check('office settings');
        await win.press('Remove');
        await dialog('remove');

        for (const mac of ['studio', 'bedroom']) {
          await win.pickMac(mac);
          for (const tab of ['Overview', 'Jobs', 'Extensions', 'Settings'] as const) {
            await win.openTab(tab);
            await check(`${mac} ${tab.toLowerCase()}`);
          }
        }
        await win.pickMac('studio');
        await win.openTab('Overview');
        await win.press('Pause for 1 hour');
        await win.press('End maintenance');
        await dialog('end maintenance', 'Not now');

        stack.jobsTake(120);
        await win.pickMac('office');
        await win.startJob(project, 'npm test');
        await expect(win.says('Job started on office')).toBeVisible();
        await check('running job with a toast');
        await win.act('npm test', 'Cancel');
        await dialog('cancel job', 'Keep running');
        for (const [name, label, , change] of conditions) {
          stack.changeMac('office-mac.local', change);
          await expect(win.mac('office')).toContainText(label, { timeout: 30_000 });
          await check(`office ${name}`);
        }
        report(guard);
      });

      test('Claude page, setup and no Macs', async ({ win, page, stack }) => {
        const guard = new Guard();
        const check = (name: string) => guard.check(page, name);
        await win.open();
        await win.claudePage();
        await check('claude');
        await win.press('Connect, Claude Desktop');
        await check('dialog connect');
        await win.answer('Connect');
        await expect(win.button('Restart Claude')).toBeVisible();
        await check('claude restart needed');
        await win.press('Show configuration');
        await check('dialog configuration');
        await win.answer('Close');
        await win.press('Sign in, office');
        await check('dialog sign in');
        await win.answer('Cancel');

        await win.addMac();
        await check('setup address');
        await win.fill('Address', 'jobs@attic-mac.local');
        await win.fill('Name it', 'garage');
        await win.press('Connect');
        await expect(win.alert()).toBeVisible();
        await check('setup no answer');
        await win.fill('Address', 'jobs@garage-mac.local');
        await win.press('Connect');
        await expect(win.heading('Is this the right Mac?')).toBeVisible();
        await check('setup verify');
        await win.fill('Password of the user jobs', 'not-it');
        await win.press('Trust and prepare');
        await expect(win.alert()).toBeVisible();
        await check('setup wrong password');
        await win.fill('Password of the user jobs', 'jobs');
        await win.press('Trust and prepare');
        await expect(win.heading('Add software, if your jobs need it')).toBeVisible({ timeout: 30_000 });
        await check('setup software');
        stack.changeMac('garage-mac.local', (m) => { m.delay_ms = 2000; });
        await win.press('Install and finish');
        await expect(win.heading('Installing software')).toBeVisible();
        await check('setup installing');
        await expect(win.heading('garage is ready')).toBeVisible({ timeout: 60_000 });
        await check('setup done');
        await win.press('Done');

        for (const mac of ['garage', 'office', 'studio', 'bedroom']) expect((await stack.call('removeMac', { mac })).status).toBe(200);
        await expect(win.heading('No Macs yet')).toBeVisible();
        await check('no Macs');
        report(guard);
      });
    });
  }
});
