// Ways through the app that the first journeys did not take.
import { expect, test } from '../fixtures';

const project = '~/Code/my-project';

test.describe('J10 more paths', () => {
  test('Output, Details, the gear and the other popover buttons take the window there', async ({ win, popover: p, shot }) => {
    await win.open();
    await p.open();
    await expect(win.heading('office')).toBeVisible();

    // The window is on another job and tab: Output picks the job of the popover.
    await win.openTab('Jobs');
    await win.picks('go test ./...').click();
    await expect(win.picks('go test ./...')).toHaveAttribute('aria-pressed', 'true');
    await win.openTab('Settings');
    await p.press('Output');
    await expect(win.tab('Jobs')).toHaveAttribute('aria-pressed', 'true');
    await expect(win.picks('npm test')).toHaveAttribute('aria-pressed', 'true');
    await expect(win.output()).toContainText('6 tests passed');
    await shot('1-output');

    await p.pick('studio');
    await p.press('Details');
    await expect(win.title('studio')).toBeVisible();
    await expect(win.tab('Overview')).toHaveAttribute('aria-pressed', 'true');
    await shot('2-details');

    await win.claudePage();
    await p.press('Settings');
    await expect(win.title('studio')).toBeVisible();
    await expect(win.tab('Settings')).toHaveAttribute('aria-pressed', 'true');
    await shot('3-gear');

    await win.claudePage();
    await p.press('Open tentacles');
    await expect(win.title('studio')).toBeVisible();

    await p.press('Add a Mac');
    await expect(win.heading('Reach the other Mac')).toBeVisible();
    await shot('4-add-a-mac');
  });

  test('Run again fills the dialog with the job and starts it', async ({ win, stack, shot }) => {
    stack.jobsTake(120);
    await win.open();
    await win.press('Run again');
    await expect(win.dialog('New job on office')).toBeVisible();
    await expect(win.field('Project folder')).toHaveValue(project);
    await expect(win.field('Command')).toHaveValue('npm test');
    await shot('5-run-again');
    await win.answer('Start job');
    await expect(win.text(/^my-project, Running for/)).toBeVisible();
    const jobs = stack.fakeMac('office-mac.local').report.jobs;
    expect(jobs).toHaveLength(3);
    expect(jobs[0].state).toBe('running');
    expect(jobs[0].command.join(' ')).toContain('npm test');
  });

  test('Run again of a job that was not started here asks for the folder', async ({ win }) => {
    await win.open();
    await win.openTab('Jobs');
    await win.picks('go test ./...').click();
    await win.press('Run again');
    await expect(win.field('Project folder')).toHaveValue('');
    await expect(win.field('Command')).toHaveValue('go test ./...');
    await expect(win.button('Start job')).toBeDisabled();
  });

  // The browser server has no clipboard: the app writes it natively. What the
  // screen hands over to be written is what can be checked here.
  test('Copy hands over the configuration on screen', async ({ win, page }) => {
    await win.open();
    await win.claudePage();
    await win.press('Show configuration');
    const shown = await win.dialog().getByText('"mcpServers"').innerText();
    const sent = page.waitForRequest((r) => r.url().endsWith('/api/copy'));
    await win.answer('Copy');
    const text = (await sent).postDataJSON().text;
    expect(text).toBe(shown);
    expect(JSON.parse(text).mcpServers.tentacles.args).toEqual(['mcp']);
    await expect(win.dialog().getByRole('button', { name: 'Copied' })).toBeVisible();
  });

  test('a lid that opens stops the job, and both screens say so', async ({ win, popover: p, stack, shot }) => {
    stack.jobsTake(120);
    await win.open();
    await win.startJob('office', project, 'npm run long');
    await expect(win.output()).toContainText('installing dependencies', { timeout: 25_000 });
    await p.open();
    await expect(p.text(/^my-project, running for/)).toBeVisible();

    // What the guard of that Mac reports when its lid is opened.
    stack.changeMac('office-mac.local', (m) => {
      Object.assign(m.report.jobs[0], { state: 'interrupted', cause: 'lid', ended: new Date().toISOString() });
      Object.assign(m.report.status, { mode: 'stopped', lid_closed: false });
    });

    await expect(win.text(/^my-project, Stopped, lid opened after/)).toBeVisible({ timeout: 30_000 });
    await expect(win.says('Stopped: the lid is open')).toBeVisible();
    await expect(win.output()).toContainText('installing dependencies');
    await expect(win.button('New job')).toBeDisabled();
    await expect(win.button('Run again')).toBeDisabled();
    await expect(p.text('Stopped after less than a minute, when the lid opened')).toBeVisible();
    await shot('6-interrupted');
    await shot('7-interrupted-popover', p.page);
    await expect.poll(() => stack.log()).toContain(
      'notification: office stopped, and so did your job | Its lid was opened after less than a minute of npm run long | Details');

    stack.changeMac('office-mac.local', (m) => {
      Object.assign(m.report.status, { mode: 'working', lid_closed: true });
    });
    await expect(win.button('Run again')).toBeEnabled({ timeout: 30_000 });
    await expect.poll(() => stack.log()).toContain('notification: office is working again | You can run npm run long once more | Run again');
  });
});
