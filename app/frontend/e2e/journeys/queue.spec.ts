// Several jobs at once on one Mac: what runs, what waits and what is paused.
import { expect, test, type Stack } from '../fixtures';
import { Guard } from '../guardrails';
import type { WindowScreen } from '../catalog/window';

const project = '~/Code/my-project';
const office = 'office-mac.local';
const why = 'needs 2.0 GB of memory, 1.1 GB are free';

interface FakeJob { name: string; state: string; command: string[]; why?: string }
const jobs = (stack: Stack): FakeJob[] => stack.fakeMac(office).report.jobs;
/** The state of the job that runs this command, as the fake Mac has it. */
const stateOf = (stack: Stack, command: string) => jobs(stack).find((j) => j.command.join(' ').includes(command))?.state;

/** Sends a job as another caller does, to have it there already. */
async function send(stack: Stack, command: string, seconds = 120) {
  stack.jobsTake(seconds);
  const answer = await stack.call('startJob', { mac: 'office', folder: project, command });
  expect(answer.status).toBe(200);
  return answer.body as { job: string; state: string };
}

const room = (stack: Stack, slots: number) => stack.changeMac(office, (m) => { m.slots = slots; });

test.describe('J14 two jobs at once', () => {
  test('both run, and cancelling one leaves the other going', async ({ win, popover: p, stack, shot }) => {
    stack.jobsTake(60);
    await win.open();
    await win.startJob(project, 'npm run build');
    await expect(win.says('Job started on office')).toBeVisible();
    await expect(win.button('New job')).toBeEnabled();
    await win.startJob(project, 'npm run lint');

    await expect(win.arm('npm run build')).toContainText('Running for');
    await expect(win.arm('npm run lint')).toContainText('Running for');
    // One output: that of the chosen arm.
    for (const command of ['npm run build', 'npm run lint']) {
      await win.choose(command);
      await expect(win.output()).toHaveCount(1);
      await expect(win.outputOf(command)).toContainText(`$ ${command}`);
    }
    await p.open();
    await expect(p.button('Output, npm run build')).toHaveCount(1);
    await expect(p.button('Cancel, npm run lint')).toHaveCount(1);
    await shot('1-both-running');
    await shot('2-popover', p.page);

    await win.act('npm run build', 'Cancel');
    await win.answer('Cancel job');
    await expect.poll(() => stateOf(stack, 'npm run build')).toBe('cancelled');
    expect(stateOf(stack, 'npm run lint')).toBe('running');
    await win.choose('npm run lint').catch(() => {});
    const lines = async () => (await win.outputOf('npm run lint').innerText()).split('\n').length;
    const before = await lines();
    await expect.poll(lines, { timeout: 30_000 }).toBeGreaterThan(before);
    await expect(p.arm('npm run build')).toHaveCount(0);
    // Alone, its buttons need not say which job they are for.
    await expect(p.button('Cancel')).toHaveCount(1);
    await shot('3-one-cancelled');

    // A finished job can be run again beside the live one.
    await win.openTab('Jobs');
    await win.picks('npm run build').click();
    await expect(win.button('Run again')).toBeEnabled();
  });
});

test.describe('J15 a job that does not fit', () => {
  test('waits with its reason, says so, and starts by itself', async ({ win, popover: p, stack, shot }) => {
    room(stack, 1);
    await win.open();
    await send(stack, 'npm run build', 25);
    await expect(win.outputOf('npm run build')).toBeVisible();
    stack.jobsTake(120);
    await win.startJob(project, 'npm run lint');

    await expect(win.says(`Job waiting on office: ${why}`)).toBeVisible();
    await expect(win.arm('npm run lint')).toContainText('Waiting');
    await expect(win.arm('npm run lint')).toContainText(why);
    await expect(win.action('npm run lint', 'Cancel')).toHaveCount(1);
    // A waiting job has no output, chosen or not.
    await win.choose('npm run lint');
    await expect(win.outputOf('npm run lint')).toHaveCount(0);
    await p.open();
    await expect(p.arm('npm run lint')).toContainText(why);
    await shot('1-waiting');
    await shot('2-popover', p.page);
    await win.openTab('Jobs');
    await expect(win.jobRow('npm run lint')).toContainText('Waiting');
    await shot('3-jobs-tab');
    await win.openTab('Overview');

    await expect(win.arm('npm run lint')).toContainText('Running for', { timeout: 60_000 });
    await expect(win.outputOf('npm run lint')).toContainText('$ npm run lint');
    await expect(p.text(why)).toHaveCount(0);
    expect(stateOf(stack, 'npm run build')).toBe('succeeded');
    await shot('4-started');
  });
});

test.describe('J16 cancel a waiting job', () => {
  const words = 'It has not started. It leaves the queue.';

  async function oneRunningOneWaiting(win: WindowScreen, stack: Stack) {
    room(stack, 1);
    await win.open();
    await send(stack, 'npm run build');
    expect((await send(stack, 'npm run lint')).state).toBe('waiting');
  }

  test('from the window', async ({ win, stack, shot }) => {
    await oneRunningOneWaiting(win, stack);
    await win.act('npm run lint', 'Cancel');
    await expect(win.dialog('Cancel this job?')).toContainText(words);
    await shot('1-window-asks');
    await win.answer('Keep running');
    expect(stateOf(stack, 'npm run lint')).toBe('waiting');
    await win.act('npm run lint', 'Cancel');
    await win.answer('Cancel job');
    await expect.poll(() => stateOf(stack, 'npm run lint')).toBe('cancelled');
    await expect(win.arm('npm run lint')).toHaveCount(0);
    expect(stateOf(stack, 'npm run build')).toBe('running');
    await shot('2-window-cancelled');
  });

  test('from the popover', async ({ win, popover: p, stack, shot }) => {
    await oneRunningOneWaiting(win, stack);
    await p.open();
    await p.act('npm run lint', 'Cancel');
    await expect(p.text(`Cancel this job? ${words}`)).toBeVisible();
    await shot('3-popover-asks', p.page);
    await p.press('Keep running');
    expect(stateOf(stack, 'npm run lint')).toBe('waiting');
    await p.act('npm run lint', 'Cancel');
    await p.press('Cancel job');
    await expect.poll(() => stateOf(stack, 'npm run lint')).toBe('cancelled');
    await expect(p.arm('npm run lint')).toHaveCount(0);
    expect(stateOf(stack, 'npm run build')).toBe('running');
    await shot('4-popover-cancelled', p.page);
  });
});

test.describe('J17 a paused job', () => {
  test('shows why and goes on', async ({ win, popover: p, stack, shot }) => {
    const reason = 'memory is short, it goes on by itself';
    await win.open();
    await send(stack, 'npm run build');
    await expect(win.output()).toContainText('installing dependencies', { timeout: 30_000 });
    await p.open();
    stack.changeMac(office, (m) => { Object.assign(m.report.jobs[0], { state: 'paused', why: reason }); });

    await expect(win.arm('npm run build')).toContainText('Paused', { timeout: 30_000 });
    await expect(win.arm('npm run build')).toContainText(reason);
    await expect(win.output()).toContainText('installing dependencies');
    await expect(win.action('npm run build', 'Cancel')).toBeEnabled();
    await expect(p.arm('npm run build')).toContainText(`Paused`);
    await expect(p.arm('npm run build')).toContainText(reason);
    await shot('1-paused');
    await shot('2-popover', p.page);

    stack.changeMac(office, (m) => { Object.assign(m.report.jobs[0], { state: 'running', why: '' }); });
    await expect(win.arm('npm run build')).toContainText('Running for', { timeout: 30_000 });
    await expect(p.text(reason)).toHaveCount(0);
  });
});

test.describe('J18 clean beside live jobs', () => {
  test('deletes the finished ones and leaves the live ones', async ({ win, stack, shot }) => {
    room(stack, 1);
    await win.open();
    await send(stack, 'npm run build');
    await send(stack, 'npm run lint');
    await win.openTab('Jobs');
    await expect(win.jobRow('go test ./...')).toBeVisible();
    await win.press('Clean finished jobs');
    await expect(win.dialog().getByRole('button', { name: 'Clean', exact: true })).toBeEnabled();
    await shot('1-clean-asks');
    await win.answer('Clean');
    await expect(win.says('Finished jobs deleted')).toBeVisible();
    await expect(win.jobRow('go test ./...')).toHaveCount(0);
    await expect(win.jobRow('npm run build')).toContainText('Running');
    await expect(win.jobRow('npm run lint')).toContainText('Waiting');
    expect(jobs(stack).map((j) => j.state).sort()).toEqual(['running', 'waiting']);
    await shot('2-cleaned');
  });
});

test.describe('J19 files of a job with its own folder', () => {
  // The fake Mac answers with one folder for every job, so this shows that the
  // job asked about is the chosen one, not that another folder's file differs.
  test('are asked of that job and arrive', async ({ win, page, stack, shot }) => {
    stack.changeMac(office, (m) => { m.report.jobs.find((j: FakeJob) => j.name === 'my-project-2').own_folder = true; });
    await win.open();
    await send(stack, 'npm run build');
    await win.openTab('Jobs');
    await win.picks('npm test').click();
    await win.press('Bring files back');
    await win.fill('File or folder', 'model.pt');
    const sent = page.waitForRequest((r) => r.url().endsWith('/api/pull'));
    await win.answer('Bring back');
    expect((await sent).postDataJSON().job).toBe('my-project-2');
    await expect(win.says(`model.pt is now in ${project}`)).toBeVisible();
    expect(stack.read('Code', 'my-project', 'model.pt')).toContain('results of a job');
    const asked = stack.read('fakemac', 'calls').split('\n').filter((l) => l.includes('job folder'));
    expect(asked).toHaveLength(1);
    expect(asked[0]).toContain('--job=my-project-2');
    await shot('1-brought');
  });
});

test.describe('J20 every screen of the queue', () => {
  test.describe.configure({ timeout: 300_000 });

  /** Two run, one of them then paused, and five wait: seven live jobs. */
  async function busy(stack: Stack) {
    for (const command of ['npm run build', 'npm run lint', 'npm run types', 'npm run docs', 'npm run e2e', 'npm run pack', 'npm run site']) {
      await send(stack, command);
    }
    stack.changeMac(office, (m) => {
      const job = m.report.jobs.find((j: FakeJob) => j.command.join(' ').includes('npm run lint'));
      Object.assign(job, { state: 'paused', why: 'memory is short, it goes on by itself' });
      m.slots = 1;
    });
  }

  for (const height of [640, 420]) {
    test(`popover, ${height} high`, async ({ win, popover: p, stack }) => {
      const guard = new Guard();
      await p.page.setViewportSize({ width: 400, height });
      await win.open();
      await p.open();
      await busy(stack);
      await expect(p.button('and 2 more')).toBeVisible({ timeout: 30_000 });
      await expect(p.arm('npm run lint')).toContainText('Paused');
      await guard.check(p.page, 'popover, seven jobs');
      await p.act('npm run types', 'Cancel');
      await expect(p.button('Keep running')).toBeVisible();
      await guard.check(p.page, 'popover, asks to cancel a waiting job');
      await p.press('Keep running');
      await p.press('and 2 more');
      await expect(win.tab('Jobs')).toHaveAttribute('aria-pressed', 'true');
      console.log(`screens checked: ${guard.seen.length}, findings: ${guard.found.length}`);
      expect(guard.found, guard.found.join('\n')).toEqual([]);
    });
  }

  for (const [width, height] of [[1180, 840], [820, 560]] as const) {
    test.describe(`window ${width}x${height}`, () => {
      test.use({ viewport: { width, height } });

      test('arms, the table and the dialogs', async ({ win, page, stack, shot }) => {
        const guard = new Guard();
        await win.open();
        await busy(stack);
        await expect(win.arm('npm run site')).toBeVisible({ timeout: 30_000 });
        await expect(win.arm('npm run lint')).toContainText('Paused');
        await guard.check(page, 'overview, seven jobs');
        await shot(`${width}-overview`);
        await win.act('npm run types', 'Cancel');
        await guard.check(page, 'dialog, cancel a waiting job');
        await win.answer('Keep running');
        await win.openTab('Jobs');
        await win.picks('npm run types').click();
        await guard.check(page, 'jobs, a waiting job chosen');
        await shot(`${width}-jobs`);
        await win.picks('npm run lint').click();
        await guard.check(page, 'jobs, a paused job chosen');
        await win.openTab('Overview');
        await win.press('New job');
        await win.fill('Project folder', project);
        await win.fill('Command', 'npm run last');
        await guard.check(page, 'new job under seven jobs');
        await win.answer('Start job');
        await expect(win.says(/^Job waiting on office:/)).toBeVisible();
        await guard.check(page, 'toast, a job waits');
        console.log(`screens checked: ${guard.seen.length}, findings: ${guard.found.length}`);
        expect(guard.found, guard.found.join('\n')).toEqual([]);
      });
    });
  }
});
