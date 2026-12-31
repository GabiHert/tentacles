// The octopus: its arms are the jobs. The keyboard alone, reduced motion, more
// jobs than arms, and jobs that come and go while the popover is open.
import { expect, test, type Stack } from '../fixtures';
import { Guard } from '../guardrails';
import type { Rows } from '../catalog/rows';

const project = '~/Code/my-project';
const office = 'office-mac.local';

async function send(stack: Stack, command: string, seconds = 300) {
  stack.jobsTake(seconds);
  const answer = await stack.call('startJob', { mac: 'office', folder: project, command });
  expect(answer.status).toBe(200);
}
const stateOf = (stack: Stack, command: string) =>
  stack.fakeMac(office).report.jobs.find((j: { command: string[] }) => j.command.join(' ').includes(command))?.state;

/** Puts this many running jobs on office at once. */
async function crowd(stack: Stack, count: number) {
  stack.changeMac(office, (m) => {
    m.slots = count;
    const started = new Date().toISOString();
    const jobs = Array.from({ length: count }, (_, i) => ({
      name: `crowd-${i}`, project: 'my-project', command: ['sh', '-c', `npm run step-${String(i + 1).padStart(2, '0')}`],
      state: 'running', started, queued: started,
    }));
    m.report.jobs = [...jobs, ...m.report.jobs.filter((j: { name: string }) => !j.name.startsWith('crowd-'))];
  });
  expect((await stack.call('refresh', { mac: 'office' })).status).toBe(200);
}

test.describe('J27 keyboard only', () => {
  test('choose a job, open its output and cancel it', async ({ win, page, stack, shot }) => {
    await win.open();
    await send(stack, 'npm run build');
    await expect(win.command('npm run build')).toHaveAttribute('aria-pressed', 'true');
    await send(stack, 'npm run lint');
    await expect(win.arm('npm run lint')).toContainText('Running for');
    // The output stays on the job it was on; the newer one has to be picked.
    await expect(win.command('npm run build')).toHaveAttribute('aria-pressed', 'true');
    const output = win.action('npm run lint', 'Output');
    await expect.poll(() => win.seen(output), 'hidden until wanted').toBe(false);

    await win.tabTo(win.command('npm run lint'));
    await page.keyboard.press('Enter');
    await expect(win.command('npm run lint')).toHaveAttribute('aria-pressed', 'true');
    await expect(win.outputOf('npm run lint')).toContainText('$ npm run lint');
    await shot('1-chosen');

    await win.tabTo(output);
    await expect.poll(() => win.seen(output), 'seen while it has the focus').toBe(true);
    await shot('2-on-output');
    await page.keyboard.press('Enter');
    await expect(win.tab('Jobs')).toHaveAttribute('aria-pressed', 'true');
    await expect(win.picks('npm run lint')).toHaveAttribute('aria-pressed', 'true');
    await expect(win.outputOf('npm run lint')).toContainText('$ npm run lint');

    await win.tabTo(win.button('Cancel job'));
    await page.keyboard.press('Enter');
    await expect(win.dialog('Cancel this job?')).toBeVisible();
    await win.tabTo(win.dialog().getByRole('button', { name: 'Cancel job', exact: true }));
    await page.keyboard.press('Enter');
    await expect.poll(() => stateOf(stack, 'npm run lint')).toBe('cancelled');
    expect(stateOf(stack, 'npm run build')).toBe('running');
    await shot('3-cancelled');
  });
});

test.describe('J28 motion', () => {
  const reaches = async (screen: Rows) => (await screen.moved()).filter((m) => m === 'animation reach').length;
  const setState = (stack: Stack, command: string, state: string, why = '') =>
    stack.changeMac(office, (m) => {
      const job = m.report.jobs.find((j: { command: string[] }) => j.command.join(' ').includes(command));
      Object.assign(job, { state, why, ...(state === 'succeeded' ? { ended: new Date().toISOString() } : {}) });
      delete m.live;
    });

  test('a job reaches out once, pulses while it runs, and all is still when the last ends', async ({ win, popover: p, stack, shot }) => {
    await send(stack, 'npm run build');
    await win.open();
    await p.open();
    for (const screen of [win, p]) {
      await expect.poll(screen.pulses).toBe(1);
      await screen.watchMotion();
    }

    await send(stack, 'npm run lint');
    for (const screen of [win, p]) {
      await expect(screen.arm('npm run lint')).toBeVisible();
      await expect.poll(screen.pulses, 'a pulse for each running job').toBe(2);
    }
    await win.page.waitForTimeout(1500);
    for (const screen of [win, p]) expect.soft(await reaches(screen), 'reaches out once').toBe(1);
    await shot('1-window');
    await shot('2-popover', p.page);

    // A paused job does not pulse, and neither does a waiting one.
    await send(stack, 'npm run types');
    setState(stack, 'npm run types', 'waiting', 'needs 2.0 GB of memory');
    setState(stack, 'npm run lint', 'paused', 'memory is short');
    await stack.call('refresh', { mac: 'office' });
    for (const screen of [win, p]) {
      await expect(screen.arm('npm run lint')).toContainText('Paused');
      await expect(screen.arm('npm run types')).toContainText('Waiting');
      await expect.poll(screen.pulses, 'only the running one').toBe(1);
      await expect.poll(screen.offArms).toEqual([]);
    }

    // The last running job ends: nothing is left moving, head and eyes too.
    setState(stack, 'npm run build', 'succeeded');
    await stack.call('refresh', { mac: 'office' });
    for (const screen of [win, p]) {
      await expect.poll(screen.pulses).toBe(0);
      await expect.poll(screen.animations, 'nothing moves').toBe(0);
    }
    await shot('3-still');
  });

  test('never a second time: not when a job moves in the list, nor when motion comes back', async ({ win, page, popover: p, stack }) => {
    stack.changeMac(office, (m) => { m.slots = 6; });
    await send(stack, 'npm run build');
    await win.open();
    await p.open();
    for (const screen of [win, p]) {
      await expect(screen.arm('npm run build')).toBeVisible();
      await screen.watchMotion();
    }
    const still = async (when: string) => {
      await win.page.waitForTimeout(1200);
      for (const screen of [win, p]) expect.soft(await reaches(screen), `one reach for each job that arrived, ${when}`).toBe(2);
    };
    await send(stack, 'npm run lint');
    await send(stack, 'npm run types');
    for (const screen of [win, p]) await expect(screen.arms().first()).toContainText('npm run types');
    await still('at first');

    // The newest one pauses, so its row moves below the running ones.
    setState(stack, 'npm run types', 'paused', 'memory is short');
    await stack.call('refresh', { mac: 'office' });
    for (const screen of [win, p]) await expect(screen.arms().last()).toContainText('npm run types');
    await still('after it moved in the list');

    for (const reducedMotion of ['reduce', 'no-preference'] as const) {
      await page.emulateMedia({ reducedMotion });
      await p.page.emulateMedia({ reducedMotion });
      await win.page.waitForTimeout(500);
    }
    for (const screen of [win, p]) await expect.poll(screen.pulses, 'motion is back').toBe(2);
    await still('after reduced motion went on and off');
  });

  test('pulses stay on their arms as rows move',async ({ win, page, popover: p, stack, shot }) => {
    stack.changeMac(office, (m) => { m.slots = 6; });
    p.followHeight();
    for (const command of ['npm run build', 'npm run lint', 'npm run types']) await send(stack, command);
    await win.open();
    await p.open();
    for (const screen of [win, p]) {
      await expect.poll(screen.pulses).toBe(3);
      await expect.poll(screen.offArms).toEqual([]);
    }

    // The question opens under the first row and pushes the others down.
    const before = (await p.arm('npm run build').boundingBox())!.y;
    await p.act('npm run types', 'Cancel');
    await expect(p.button('Keep running')).toBeVisible();
    expect((await p.arm('npm run build').boundingBox())!.y, 'the rows below moved').toBeGreaterThan(before + 20);
    await expect.poll(p.offArms).toEqual([]);
    expect(await p.pulses()).toBe(3);
    await shot('4-question', p.page);
    await p.press('Keep running');
    await expect.poll(p.offArms).toEqual([]);

    // A job arrives above, then the window gets narrower.
    await send(stack, 'npm run docs');
    for (const screen of [win, p]) {
      await expect.poll(screen.pulses).toBe(4);
      await expect.poll(screen.offArms).toEqual([]);
    }
    await page.setViewportSize({ width: 820, height: 560 });
    await expect.poll(win.offArms).toEqual([]);
    expect(await win.pulses()).toBe(4);
    await shot('5-narrow');
  });

  test('with reduced motion nothing moves', async ({ win, page, popover: p, stack, shot }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await p.page.emulateMedia({ reducedMotion: 'reduce' });
    await send(stack, 'npm run build');
    await win.open();
    await p.open();
    for (const screen of [win, p]) {
      await expect(screen.arm('npm run build')).toBeVisible();
      await screen.watchMotion();
    }
    await send(stack, 'npm run lint');
    for (const screen of [win, p]) await expect(screen.arm('npm run lint')).toBeVisible();
    await win.page.waitForTimeout(1500);
    for (const screen of [win, p]) {
      expect(await screen.animations()).toBe(0);
      expect(await screen.moved()).toEqual([]);
    }
    await shot('6-calm');
  });

  test('reduced motion switched on while the page is open stops it all', async ({ win, page, popover: p, stack }) => {
    stack.changeMac(office, (m) => { m.slots = 6; });
    await send(stack, 'npm run build');
    await send(stack, 'npm run lint');
    await win.open();
    await p.open();
    for (const screen of [win, p]) await expect.poll(screen.pulses).toBe(2);

    await page.emulateMedia({ reducedMotion: 'reduce' });
    await p.page.emulateMedia({ reducedMotion: 'reduce' });
    for (const screen of [win, p]) await expect.poll(screen.animations, 'stopped by the preference').toBe(0);
    await send(stack, 'npm run types');
    for (const screen of [win, p]) {
      await expect(screen.arm('npm run types')).toBeVisible();
      await win.page.waitForTimeout(600);
      expect(await screen.animations()).toBe(0);
    }

    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await p.page.emulateMedia({ reducedMotion: 'no-preference' });
    for (const screen of [win, p]) {
      await expect.poll(screen.pulses, 'and back when it is off').toBe(3);
      await expect.poll(screen.offArms).toEqual([]);
    }
  });
});

test.describe('J29 more jobs than arms', () => {
  test.describe.configure({ timeout: 300_000 });

  for (const [count, popoverMore, windowMore] of [[8, 3, 0], [20, 15, 12]] as const) {
    for (const [width, height] of [[1180, 840], [820, 560]] as const) {
      test(`${count} jobs at ${width}x${height}`, async ({ win, page, popover: p, stack, shot }) => {
        const guard = new Guard();
        await page.setViewportSize({ width, height });
        p.followHeight();
        await win.open();
        await p.open();
        await crowd(stack, count);

        await expect(win.arms()).toHaveCount(8);
        await expect(p.arms()).toHaveCount(5);
        await expect(p.button(`and ${popoverMore} more`)).toBeAttached();
        if (windowMore) await expect(win.button(`and ${windowMore} more`)).toBeVisible();
        else await expect(win.text(/^and \d+ more$/)).toHaveCount(0);
        // The footer stays in sight, whatever the list holds.
        await expect(p.button('Open tentacles')).toBeInViewport();
        await expect(p.button('Settings')).toBeInViewport();
        expect(Math.max(...p.heights)).toBeLessThanOrEqual(640);
        await shot(`${count}-${width}-overview`);
        await shot(`${count}-${width}-popover`, p.page);
        await guard.check(page, `overview, ${count} jobs`);
        await guard.check(p.page, `popover, ${count} jobs`);

        // Every one of them is on the Jobs tab.
        await p.button(`and ${popoverMore} more`).click();
        await expect(win.tab('Jobs')).toHaveAttribute('aria-pressed', 'true');
        await expect(win.jobRow(`npm run step-${String(count).padStart(2, '0')}`)).toHaveCount(1);
        await guard.check(page, `jobs tab, ${count} jobs`);
        console.log(`screens checked: ${guard.seen.length}, findings: ${guard.found.length}`);
        expect(guard.found, guard.found.join('\n')).toEqual([]);
      });
    }
  }
});

test.describe('J30 jobs come and go while the popover is open', () => {
  test('one arrives, another ends, and a question about a third stays', async ({ popover: p, stack, shot }) => {
    p.followHeight();
    await send(stack, 'npm run short', 20);
    await p.open();
    await expect(p.arms()).toHaveCount(1);
    await expect(p.button('Cancel')).toHaveCount(1);
    const alone = p.heights.at(-1)!;

    await send(stack, 'npm run long');
    await expect(p.arms()).toHaveCount(2);
    await expect(p.button('Cancel, npm run long')).toHaveCount(1);
    await expect.poll(() => p.heights.at(-1)!).toBeGreaterThan(alone);
    await shot('1-arrived', p.page);
    await p.act('npm run long', 'Cancel');
    await expect(p.button('Keep running')).toBeVisible();

    await expect(p.arm('npm run short')).toHaveCount(0, { timeout: 40_000 });
    await expect(p.arms()).toHaveCount(1);
    await expect(p.arm('npm run long')).toContainText('Running for');
    // The question was about the job that goes on.
    await expect(p.text('Cancel this job? Its output is kept.')).toBeVisible();
    await shot('2-one-ended', p.page);
    await p.press('Cancel job');
    await expect.poll(() => stateOf(stack, 'npm run long')).toBe('cancelled');
    expect(stateOf(stack, 'npm run short')).toBe('succeeded');
  });
});
