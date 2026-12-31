// Behaviour of the new look that was asked for after its first click-through.
import { expect, test } from '../fixtures';

const project = '~/Code/my-project';
const office = 'office-mac.local';

test.describe('J31 a half-written new job', () => {
  test('comes back after "Cancel this job?" is answered', async ({ win, stack, shot }) => {
    stack.jobsTake(120);
    await stack.call('startJob', { mac: 'office', folder: project, command: 'npm run build' });
    await win.open();
    await win.press('New job');
    await win.fill('Project folder', project);
    await win.fill('Command', 'half written');
    await win.act('npm run build', 'Cancel');
    await expect(win.dialog('Cancel this job?')).toBeVisible();
    await win.answer('Keep running');
    await expect(win.field('Command')).toHaveValue('half written');
    await expect(win.field('Project folder')).toHaveValue(project);
    await shot('1-still-there');
  });
});

test.describe('J32 jobs with equal commands', () => {
  test('are told apart, and a waiting one has no Output', async ({ win, popover: p, stack, shot }) => {
    stack.jobsTake(120);
    stack.changeMac(office, (m) => { m.slots = 2; });
    for (let i = 0; i < 3; i++) await stack.call('startJob', { mac: 'office', folder: project, command: 'make' });
    await win.open();
    await p.open();
    for (const screen of [win, p]) {
      await expect(screen.button('Cancel, make, 1 of 3')).toHaveCount(1);
      await expect(screen.button('Cancel, make, 3 of 3')).toHaveCount(1);
      await expect(screen.button('Output, make, 1 of 3')).toHaveCount(1);
      await expect(screen.button('Output, make, 3 of 3')).toHaveCount(0);
    }
    await shot('1-three-equal', p.page);
  });
});

test.describe('J33 jobs that only wait', () => {
  test('leave the newest finished one on the Overview with its output', async ({ win, stack, shot }) => {
    stack.changeMac(office, (m) => {
      const now = new Date().toISOString();
      m.report.jobs.unshift({ name: 'held', project: 'my-project', command: ['sh', '-c', 'npm run held'], state: 'waiting', why: 'needs 2.0 GB of memory', queued: now });
    });
    await stack.call('refresh', { mac: 'office' });
    await win.open();
    await expect(win.arm('npm run held')).toBeVisible();
    await expect(win.arm('npm test')).toBeVisible();
    await expect(win.output()).toContainText('6 tests passed');
    await shot('1-finished-stays');
  });
});

test.describe('J34 words, toast and times', () => {
  test('the banner says it once, the toast clears the numbers and the times are whole', async ({ win, page, stack, shot }) => {
    stack.jobsTake(120);
    await win.open();
    await win.press('Pause for 1 hour');
    await expect(win.says(/^Maintenance until/)).toBeVisible();
    await expect(win.text(/Guard paused until/)).toHaveCount(0);
    await win.startJob(project, 'npm run build');
    await expect(win.says('Job started on office')).toBeVisible();
    await shot('1-toast');
    const covered = await win.covered(win.numbers());
    expect(covered).toEqual([]);
    for (const [width, height] of [[1180, 840], [820, 560]] as const) {
      await page.setViewportSize({ width, height });
      await win.openTab('Jobs');
      const time = win.jobRow('npm run build').getByRole('cell').last();
      await expect(time).toHaveText('less than a minute');
      expect(await win.cut(time), `cut at ${width}`).toBe(false);
    }
  });
});
