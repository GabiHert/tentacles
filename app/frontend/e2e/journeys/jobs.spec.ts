import { expect, test } from '../fixtures';

const project = '~/Code/my-project';

test.describe('J2 jobs', () => {
  test('a job from the form to its files back on this Mac', async ({ win, stack, shot }) => {
    stack.jobsTake(20);
    await win.open();
    await expect(win.title('office')).toBeVisible();

    await win.press('New job');
    await expect(win.dialog('New job on office')).toBeVisible();
    // Part of the page, not a box over it.
    await expect(win.dialog()).not.toHaveAttribute('aria-modal', 'true');
    await expect(win.button('New job')).toBeDisabled();
    await expect(win.button('Start job')).toBeDisabled();
    await win.type('Project folder', project);
    await win.type('Command', 'npm ci && npm test');
    await shot('1-new-job');
    await win.answer('Start job');

    await expect(win.says('Job started on office')).toBeVisible();
    await expect(win.arm('npm ci && npm test')).toContainText('Running for');
    await expect(win.arm('npm ci && npm test')).toContainText('my-project');
    await expect(win.output()).toContainText('$ ');
    await expect(win.output()).toContainText('npm ci && npm test');
    const early = (await win.output().innerText()).split('\n').length;
    await expect.poll(async () => (await win.output().innerText()).split('\n').length, { timeout: 15_000 }).toBeGreaterThan(early + 1);
    await shot('2-output-growing');

    // Another job may be sent while this one runs.
    await expect(win.button('New job')).toBeEnabled();

    await expect(win.arm('npm ci && npm test')).toContainText('Succeeded', { timeout: 30_000 });
    await expect(win.arm('npm ci && npm test')).toContainText('in less than a minute');
    await expect(win.output()).toContainText('6 tests passed');
    await shot('3-succeeded');

    expect(stack.has('Code', 'my-project', 'dist')).toBe(false);
    await win.press('Bring files back');
    await expect(win.field('File or folder')).toHaveValue('dist');
    await shot('4-bring-back');
    await win.answer('Bring back');
    await expect(win.says(`dist is now in ${project}`)).toBeVisible();
    expect(stack.read('Code', 'my-project', 'dist', 'index.html')).toContain('Built on a demo Mac');
    expect(stack.read('Code', 'my-project', 'dist', 'app.js')).toContain('built on a demo Mac');
    await shot('5-files-back');
  });

  test('a job that starts while the form is open does not refuse the second one', async ({ win, stack, shot }) => {
    stack.jobsTake(120);
    await win.open();
    await win.press('New job');
    await win.type('Project folder', project);
    await win.type('Command', 'npm test');
    // Claude starts a job on that Mac meanwhile: it joins the arms above the form.
    const first = await stack.call('startJob', { mac: 'office', folder: project, command: 'npm run build' });
    expect(first.status).toBe(200);
    await expect(win.arm('npm run build')).toContainText('Running for');
    await expect(win.field('Command')).toHaveValue('npm test');
    await win.answer('Start job');
    await expect(win.says('Job started on office')).toBeVisible();
    await expect(win.dialog()).toHaveCount(0);
    await shot('6-second-job');
    expect(stack.fakeMac('office-mac.local').report.jobs.filter((j: { state: string }) => j.state === 'running')).toHaveLength(2);
  });

  test('a failing job shows its exit code', async ({ win, stack, shot }) => {
    stack.jobsTake(4);
    await win.open();
    await win.startJob(project, 'make fail');
    await expect(win.arm('make fail')).toContainText('Failed', { timeout: 25_000 });
    await expect(win.arm('make fail')).toContainText('exit code 1 after');
    await expect(win.output()).toContainText('1 test failed, exit code 1');
    await win.openTab('Jobs');
    await expect(win.jobRow('make fail')).toContainText('Failed, exit code 1');
    await shot('7-failed');
  });

  test('cancel asks first and keeps the output, clean asks first', async ({ win, stack, shot }) => {
    stack.jobsTake(120);
    await win.open();
    await win.startJob(project, 'npm run long');
    await expect(win.output()).toContainText('installing dependencies', { timeout: 25_000 });

    await win.act('npm run long', 'Cancel');
    await expect(win.dialog('Cancel this job?')).toBeVisible();
    await shot('8-cancel-asks');
    await win.answer('Keep running');
    await expect(win.arm('npm run long')).toContainText('Running for');
    expect(stack.fakeMac('office-mac.local').report.jobs[0].state).toBe('running');

    await win.act('npm run long', 'Cancel');
    await win.answer('Cancel job');
    await expect(win.arm('npm run long')).toContainText('Cancelled');
    await expect(win.output()).toContainText('installing dependencies');
    await shot('9-cancelled');

    await win.openTab('Jobs');
    await expect(win.jobRow('npm run long')).toContainText('Cancelled');
    await win.press('Clean finished jobs');
    await expect(win.dialog('Clean finished jobs?')).toBeVisible();
    await shot('10-clean-asks');
    await win.answer('Cancel');
    await expect(win.jobRow('npm run long')).toBeVisible();
    expect(stack.fakeMac('office-mac.local').report.jobs.length).toBe(3);

    await win.press('Clean finished jobs');
    await win.answer('Clean');
    await expect(win.says('Finished jobs deleted')).toBeVisible();
    await expect(win.heading('No jobs yet')).toBeVisible();
    expect(stack.fakeMac('office-mac.local').report.jobs).toEqual([]);
    await shot('11-cleaned');
  });
});
