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

test.describe('J28 reduced motion', () => {
  /** A job arrives on a screen that is open; what moved then. */
  async function arrives(screen: Rows, stack: Stack) {
    await expect(screen.arm('npm run build')).toBeVisible();
    await screen.watchMotion();
    await send(stack, 'npm run lint');
    await expect(screen.arm('npm run lint')).toBeVisible();
    await screen.page.waitForTimeout(600);
    return screen.moved();
  }

  for (const reducedMotion of ['reduce', 'no-preference'] as const) {
    test(`a job arrives, motion ${reducedMotion}`, async ({ win, page, popover: p, stack, shot }) => {
      await page.emulateMedia({ reducedMotion });
      await p.page.emulateMedia({ reducedMotion });
      await send(stack, 'npm run build');
      await win.open();
      await p.open();
      const inWindow = await arrives(win, stack);
      await shot(`${reducedMotion}-window`);
      const inPopover = await p.moved().catch(() => []);
      // The popover was open too, but not watched: watch it for the next one.
      await p.watchMotion();
      await send(stack, 'npm run types');
      await expect(p.arm('npm run types')).toBeVisible();
      await p.page.waitForTimeout(600);
      const popoverMoved = await p.moved();
      console.log(`motion ${reducedMotion}: window ${inWindow.length} ${[...new Set(inWindow)]}, popover ${popoverMoved.length} ${[...new Set(popoverMoved)]}, before ${inPopover}`);
      if (reducedMotion === 'reduce') {
        expect(inWindow).toEqual([]);
        expect(popoverMoved).toEqual([]);
      } else {
        // The same arrival does move without the preference, so the check sees motion.
        expect(inWindow).toContain('animation reach');
        expect(popoverMoved).toContain('animation reach');
      }
    });
  }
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
