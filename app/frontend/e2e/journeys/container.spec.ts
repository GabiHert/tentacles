// Container jobs: the same queue, with an image after the project.
import type { Locator } from '@playwright/test';
import { expect, test, type Stack } from '../fixtures';
import { Guard } from '../guardrails';

const project = '~/Code/my-project';
const office = 'office-mac.local';
const long = 'registry.example.com/team/tools/builder-with-an-exceptionally-long-descriptive-image-name-for-every-platform:22.1.0-bookworm-slim-20241224';

interface FakeJob { name: string; state: string; command: string[]; image?: string; keep?: boolean; memory_gb?: number }
const jobs = (stack: Stack): FakeJob[] => stack.fakeMac(office).report.jobs;
const jobOf = (stack: Stack, command: string) => jobs(stack).find((j) => j.command.join(' ').includes(command))!;

async function send(stack: Stack, command: string, more: object = {}, seconds = 120) {
  stack.jobsTake(seconds);
  const answer = await stack.call('startJob', { mac: 'office', folder: project, command, ...more });
  expect(answer.status).toBe(200);
}

test.describe('J21 a container job beside a plain one', () => {
  test('both run, show their kind and end', async ({ win, popover: p, stack, shot }) => {
    await win.open();
    await send(stack, 'npm run e2e', { image: 'node:22' }, 25);
    await send(stack, 'npm run lint', {}, 25);
    await expect(win.row('npm run e2e')).toContainText('my-project, node:22, Running for');
    await expect(win.row('npm run lint')).toContainText('my-project, Running for');
    await p.open();
    await expect(p.text('my-project, node:22, running for less than a minute')).toBeVisible();
    await expect(p.text('my-project, running for less than a minute')).toBeVisible();
    await shot('1-both-running');
    await shot('2-popover', p.page);

    await expect.poll(() => jobs(stack).filter((j) => j.state === 'running').length, { timeout: 60_000 }).toBe(0);
    await win.openTab('Jobs');
    await expect(win.jobRow('npm run e2e')).toContainText('Succeeded');
    await expect(win.jobRow('npm run lint')).toContainText('Succeeded');
    await win.picks('npm run e2e').click();
    await expect(win.main()).toContainText('my-project, node:22, Succeeded in');
    await win.picks('npm run lint').click();
    await expect(win.main()).toContainText('my-project, Succeeded in');
    await shot('3-both-ended');
  });
});

test.describe('J22 Run again of a container job', () => {
  test('keeps its image, memory and keep', async ({ win, page, stack, shot }) => {
    await win.open();
    await send(stack, 'npm run pack', { image: 'node:22', memoryGB: 3, keep: true }, 4);
    await expect(win.row('npm run pack')).toContainText('my-project, node:22, Succeeded in', { timeout: 40_000 });

    stack.jobsTake(120);
    await win.press('Run again');
    await expect(win.dialog('New job on office')).toContainText('Runs in that folder, in a container of node:22');
    await expect(win.field('Command')).toHaveValue('npm run pack');
    await shot('1-run-again');
    const sent = page.waitForRequest((r) => r.url().endsWith('/api/startJob'));
    await win.answer('Start job');
    expect((await sent).postDataJSON()).toMatchObject({ image: 'node:22', memoryGB: 3, keep: true });

    await expect.poll(() => jobs(stack).filter((j) => j.command.join(' ').includes('npm run pack')).length).toBe(2);
    // What reached the Mac: the newest job is first.
    expect(jobOf(stack, 'npm run pack')).toMatchObject({ state: 'running', image: 'node:22', memory_gb: 3, keep: true });
    const calls = stack.read('fakemac', 'calls').split('\n');
    const reserve = calls.filter((l) => l.includes('job reserve')).at(-1)!;
    expect(reserve).toContain('--image=node:22');
    expect(reserve).toContain('--memory=3');
    expect(calls.filter((l) => l.includes('job queue')).at(-1)!).toContain('--keep');
    await shot('2-started');
  });
});

test.describe('J23 a container job on a Mac without the extension', () => {
  // The fake Mac does not know which extensions run containers: it is told to
  // refuse with the words of the real one. What this shows is that the app
  // passes them on and copies nothing.
  const says = 'no installed extension runs containers; tentacles extend orbstack adds one';
  const shown = 'No installed extension runs containers; tentacles extend orbstack adds one';

  test('says what to add, and copies nothing', async ({ win, stack, shot }) => {
    await win.open();
    await send(stack, 'npm run pack', { image: 'node:22' }, 4);
    await expect(win.row('npm run pack')).toContainText('Succeeded', { timeout: 40_000 });
    stack.changeMac(office, (m) => { m.report.extensions = []; m.fail = { reserve: says }; });
    const copies = () => stack.read('fakemac', 'calls').split('\n').filter((l) => l.startsWith('rsync ')).length;
    const before = copies();
    const had = jobs(stack).length;

    await win.press('Run again');
    await win.answer('Start job');
    await expect(win.dialog().getByRole('alert')).toHaveText(shown);
    await shot('1-refused');
    expect(copies()).toBe(before);
    expect(jobs(stack)).toHaveLength(had);
    await expect(win.field('Command')).toHaveValue('npm run pack');
  });
});

/** The column a button sits in within its box, to compare two rows. */
async function column(button: Locator, box: Locator) {
  const [b, a] = [(await button.boundingBox())!, (await box.boundingBox())!];
  return Math.round(b.x - a.x);
}

/** The name stays clear of the buttons and inside what holds it. */
async function clearOf(name: Locator, buttons: Locator[], inside: { right: number }) {
  const n = (await name.boundingBox())!;
  expect.soft(n.x + n.width, 'the image name ends inside its box').toBeLessThanOrEqual(inside.right + 1);
  for (const button of buttons) {
    const b = (await button.boundingBox())!;
    const over = n.x < b.x + b.width && b.x < n.x + n.width && n.y < b.y + b.height && b.y < n.y + n.height;
    expect.soft(over, 'the image name runs under a button').toBe(false);
    expect.soft(b.x + b.width, 'the button stays inside').toBeLessThanOrEqual(inside.right + 1);
  }
}
const rightOf = async (of: Locator) => { const b = (await of.boundingBox())!; return { right: b.x + b.width }; };

test.describe('J24 a long image name', () => {
  for (const [width, height] of [[1180, 840], [820, 560]] as const) {
    test.describe(`window ${width}x${height}`, () => {
      test.use({ viewport: { width, height } });

      test('leaves the buttons where they are', async ({ win, page, stack, shot }) => {
        const guard = new Guard();
        await win.open();
        await send(stack, 'npm run short');
        await send(stack, 'npm run long', { image: long });
        stack.changeMac(office, (m) => { m.slots = 2; });
        await send(stack, 'npm run waits', { image: long });
        const card = (command: string) => win.card(command);
        await expect(card('npm run long')).toBeVisible();
        const name = card('npm run long').getByTitle(long);
        await expect(name).toHaveText(long.slice(long.lastIndexOf('/') + 1));
        await card('npm run long').scrollIntoViewIfNeeded();
        await shot(`${width}-overview`);
        const cancel = (command: string) => card(command).getByRole('button', { name: `Cancel job, ${command}` });
        await clearOf(name, [cancel('npm run long')], await rightOf(card('npm run long')));
        expect.soft(await column(cancel('npm run long'), card('npm run long')), 'Cancel job keeps its column')
          .toBe(await column(cancel('npm run short'), card('npm run short')));

        const waiting = win.row('npm run waits');
        const line = win.button('Cancel, npm run waits');
        await clearOf(waiting.getByTitle(long), [line], await rightOf(waiting));
        await guard.check(page, 'overview, long image');

        // The dialog of Run again names it too.
        await win.press('Cancel job, npm run long');
        await win.answer('Cancel job');
        await win.openTab('Jobs');
        await win.picks('npm run long').click();
        await expect(win.button('Run again')).toBeVisible();
        const shown = win.card('npm run long');
        await clearOf(shown.getByTitle(long), [win.button('Run again'), win.button('Bring files back')], await rightOf(shown));
        await shot(`${width}-jobs`);
        await win.press('Run again');
        await clearOf(win.dialog().getByTitle(long), [], await rightOf(win.dialog()));
        await guard.check(page, 'Run again, long image');
        await shot(`${width}-run-again`);
        expect(guard.found, guard.found.join('\n')).toEqual([]);
      });
    });
  }

  test('in the popover', async ({ popover: p, stack, shot }) => {
    const guard = new Guard();
    await p.open();
    await send(stack, 'npm run short');
    await send(stack, 'npm run long', { image: long });
    const name = p.page.getByTitle(long);
    await expect(name).toBeVisible();
    await shot('popover', p.page);
    const output = (command: string) => p.button(`Output, ${command}`);
    await clearOf(name, [output('npm run long'), p.button('Cancel, npm run long')], { right: 400 });
    const x = async (command: string) => Math.round((await output(command).boundingBox())!.x);
    expect.soft(await x('npm run long'), 'Output sits as on a plain row').toBe(await x('npm run short'));
    await guard.check(p.page, 'popover, long image');
    expect(guard.found, guard.found.join('\n')).toEqual([]);
  });
});

test.describe('J25 the seeded queue, with its container job', () => {
  test.use({ seededQueue: true });

  for (const [width, height] of [[1180, 840], [820, 560]] as const) {
    test(`every screen of it at ${width}x${height}`, async ({ win, page, popover: p, shot }) => {
      const guard = new Guard();
      await page.setViewportSize({ width, height });
      await p.page.setViewportSize({ width: 400, height: width === 1180 ? 640 : 420 });
      await win.open();
      await expect(win.row('npm run build')).toContainText('my-project, node:22, Running for 3 min');
      await guard.check(page, 'seeded overview');
      await shot(`${width}-overview`);
      await p.open();
      await expect(p.text('my-project, node:22, running for 3 min')).toBeVisible();
      await guard.check(p.page, 'seeded popover');
      await win.openTab('Jobs');
      await win.picks('npm run build').click();
      await expect(win.main()).toContainText('my-project, node:22, Running for');
      await guard.check(page, 'seeded jobs, container job chosen');
      expect(guard.found, guard.found.join('\n')).toEqual([]);
    });
  }
});
