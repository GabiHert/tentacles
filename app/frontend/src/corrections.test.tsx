// What a review found: questions that outlived their subject, buttons that sent
// twice, and words that claimed what did not happen.
import { act, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { Job, Setup as SetupState, State } from './api';
import { Popover } from './popover/Popover';
import { extension, job, office, setup, state, studio } from './scenes/data';
import { Setup } from './setup/Setup';
import { stripAnsi } from './shared/format';
import { click, disabled, fail, has, lacks, mount, never, said, type } from './test/harness';
import { Window, type WindowInitial } from './window/Window';

const run = (name: string, s: Job['state'] = 'running', more: Partial<Job> = {}) => job(name, `cmd-${name}`, 'api', s, 5, more);
const one = (more: Parameters<typeof office>[0]) => state({ macs: [office(more), studio()] });
const popover = (s: State, handlers = {}) => mount((x) => <Popover state={x} />, s, handlers);
const win = (s: State, initial: WindowInitial = {}, handlers = {}) => mount((x) => <Window state={x} initial={initial} />, s, handlers);
const gone = () => expect(screen.queryByRole('dialog')).toBeNull();

describe('a question ends with what it was about', () => {
  it('drops the popover question when its job ends, and does not move it to the next', async () => {
    const p = popover(one({ jobs: [run('old')] }));
    await click('Cancel');
    await p.update(one({ jobs: [run('old', 'succeeded')] }));
    lacks('Cancel this job?');
    await p.update(one({ jobs: [run('new'), run('old', 'succeeded')] }));
    lacks('Cancel this job?');
    expect(p.sent('cancelJob')).toEqual([]);
  });

  it('drops the popover question of a job replaced between two states', async () => {
    const p = popover(one({ jobs: [run('old')] }));
    await click('Cancel');
    await p.update(one({ jobs: [run('new'), run('old', 'succeeded')] }));
    lacks('Cancel this job?');
  });

  it('drops "End it" when maintenance is over', async () => {
    const p = popover(one({ mode: 'maintenance', lidClosed: false }));
    await click('End maintenance');
    await p.update(one({ mode: 'working' }));
    lacks('Its lid is open');
    await p.update(one({ mode: 'maintenance', lidClosed: false }));
    lacks('Its lid is open');
  });

  it('shuts the cancel dialog when its job ends', async () => {
    const w = win(one({ jobs: [run('a')] }));
    await click('Cancel');
    await w.update(one({ jobs: [run('b'), run('a', 'succeeded')] }));
    gone();
  });

  it('shuts the clean dialog when there is nothing left to clean', async () => {
    const w = win(one({ jobs: [run('a', 'succeeded')] }), { tab: 'jobs' });
    await click('Clean finished jobs');
    await w.update(one({ jobs: [] }));
    gone();
  });

  it('shuts the bring back dialog when its job is gone', async () => {
    const w = win(one({ jobs: [run('a', 'succeeded')] }), { tab: 'jobs' });
    await click('Bring files back');
    await w.update(one({ jobs: [] }));
    gone();
  });

  it('shuts the resume dialog when maintenance is over', async () => {
    const w = win(one({ mode: 'maintenance', lidClosed: false }));
    await click('End maintenance');
    await w.update(one({ mode: 'stopped', lidClosed: false }));
    gone();
  });

  it('shuts the password dialog when the guard answers, the Mac is current or the software works', async () => {
    const guard = win(one({ mode: 'unprotected' }));
    await click('Repair');
    await guard.update(one({ mode: 'working' }));
    gone();
    guard.unmount();

    const update = win(one({ versionState: 'old' }), { tab: 'settings' });
    await click('Update office');
    await update.update(one({ versionState: 'current' }));
    gone();
    update.unmount();

    const install = win(one({ extensions: [extension('disk-limit', 'none')] }), { tab: 'extensions' });
    await click('Install, Disk limit');
    await install.update(one({ extensions: [extension('disk-limit', 'ok')] }));
    gone();
  });

  it('shuts any dialog of a Mac that left the list', async () => {
    const w = win(one({ mode: 'unprotected' }));
    await click('Repair');
    await w.update(state({ macs: [studio()] }));
    gone();
    w.unmount();
    const r = win(one({}), { tab: 'settings' });
    await click('Remove');
    await r.update(state({ macs: [studio()] }));
    gone();
  });
});

describe('popover', () => {
  it('keeps the error when the notice changes its height', async () => {
    const height = vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(function (this: HTMLElement) {
      return this.parentElement?.className === 'pop-list' ? (document.querySelector('.pop-notice') ? 560 : 500) : 0;
    });
    try {
      const p = popover(state(), { pause: fail('connection') });
      await click('Pause for 1 hour');
      has('The connection to office dropped. Try again.');
      expect(p.sent('popoverHeight').at(-1)).toEqual({ height: 560 });
    } finally {
      height.mockRestore();
    }
  });
});

describe('busy', () => {
  it('gives the message of the app update', async () => {
    const s = state();
    popover({ ...s, app: { ...s.app, update: { state: 'new', latest: '0.5.1' } } }, { installUpdate: fail('busy', 'The app is still working on a Mac.') });
    await click('Update');
    has('The app is still working on a Mac.');
    lacks('A job is already running');
  });

  it('gives the message for a Mac that cannot be removed now', async () => {
    win(state(), { tab: 'settings' }, { removeMac: fail('busy', 'That Mac is busy with something else.') });
    await click('Remove');
    await click('Remove', -1);
    has('That Mac is busy with something else.');
    lacks('A job is already running');
  });

  it('passes on that an older Mac is still running one', async () => {
    win(one({ jobs: [] }), {}, { startJob: fail('busy', 'A job is already running on office.') });
    await click('New job');
    await type('Project folder', '~/code/api');
    await type('Command', 'make');
    await click('Start job');
    has('A job is already running on office.');
  });
});

const item = (id: string, s: SetupState['items'][number]['state'], more = {}) => ({ id, state: s, ...more });
const adding = (step: SetupState['step'], items: SetupState['items'] = [], more = {}) => state({ macs: [studio()], setup: setup(step, { items, ...more }) });
const add = (s: State, handlers = {}, onLeave?: () => void) => mount((x) => <Setup state={x} onDone={() => {}} onLeave={onLeave} />, s, handlers);
const none = (name: string) => expect(screen.queryByRole('button', { name })).toBeNull();
const guardFailed = [item('key', 'done'), item('access', 'done'), item('guard', 'failed', { error: 'connection' })];

describe('setup', () => {
  it('waits for the other software before offering to finish without one', async () => {
    const w = add(adding('installing', [item('orbstack', 'failed', { error: 'download' }), item('claude-code', 'working')]));
    none('Finish without it');
    none('Try again');
    await w.update(adding('installing', [item('orbstack', 'failed', { error: 'download' }), item('claude-code', 'done')]));
    expect(screen.getByRole('button', { name: 'Finish without it' })).toBeTruthy();
  });

  it('counts the waiting software as over once the install has ended', async () => {
    const items = [item('orbstack', 'failed', { error: 'download' }), item('claude-code', 'waiting')];
    const w = add(adding('software'), { setupInstall: () => ({}) });
    await click('Install and finish');
    await w.update(adding('installing', items));
    expect(screen.getByRole('button', { name: 'Finish without it' })).toBeTruthy();
  });

  it('sends one "Try again" at a time', async () => {
    const w = add(adding('preparing', guardFailed), { setupPrepare: never });
    await click('Try again');
    disabled('Try again');
    expect(w.sent('setupPrepare')).toHaveLength(1);
  });

  it('forgets an error once the setup has moved on', async () => {
    const w = add(adding('preparing', guardFailed), { setupPrepare: fail('busy', 'That is already under way.') });
    await click('Try again');
    await w.update(adding('software'));
    lacks('That is already under way.');
  });

  it('cancels a failed preparation, back to where the person was', async () => {
    const leave = vi.fn();
    const w = add(adding('preparing', guardFailed), {}, leave);
    await click('Cancel');
    expect(w.sent('setupStop')).toEqual([{}]);
    expect(leave).toHaveBeenCalled();
  });

  it('asks for an expired password again', async () => {
    const answers = [fail('expired'), never];
    const w = add(adding('preparing', guardFailed), { setupPrepare: () => answers.shift()!() });
    await click('Try again');
    has('The password is not kept for long. Type it again.');
    lacks('That password was refused');
    await type('Password of the user jobs', 'x');
    await click('Trust and prepare');
    expect(w.sent('setupPrepare').at(-1)).toEqual({ password: 'x' });
  });

  it('asks again for a password that expired before the install, and keeps the choices', async () => {
    const answers = [fail('expired'), never];
    const w = add(adding('software'), { setupInstall: () => answers.shift()!(), setupPrepare: () => ({}) });
    await click(/^OrbStack/);
    await click('Install and finish');
    has('The password is not kept for long. Type it again.');
    await w.update(adding('verify'));
    has('The password is not kept for long. Type it again.');
    await type('Password of the user jobs', 'x');
    await click('Trust and prepare');
    await w.update(adding('preparing', [item('key', 'done')]));
    await w.update(adding('software'));
    lacks('not kept for long');
    await click('Install and finish');
    expect(w.sent('setupInstall').at(-1)).toEqual({ extensions: ['disk-limit'] });
  });

  it('shows the password field for an expired install even before the service says so', async () => {
    add(adding('installing', [item('orbstack', 'failed', { error: 'other' })]), { setupInstall: fail('expired') });
    await click('Try again');
    has('The password is not kept for long. Type it again.');
    expect(screen.getByLabelText('Password of the user jobs')).toBeTruthy();
  });

  it('offers only software this Mac has a script for', () => {
    const extensions = [{ ...extension('ollama', 'ok'), own: true }, { ...extension('ollama', 'ok'), name: 'theirs', title: 'Theirs', own: false }];
    add(state({ macs: [studio({ extensions })], setup: setup('software') }));
    has('Ollama');
    lacks('Theirs');
  });

  it('focuses the title when the step changes, so it is read', async () => {
    const w = add(adding('software'));
    expect(document.activeElement).toBe(document.body);
    await w.update(adding('done'));
    expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1 }));
  });
});

describe('jobs and their output', () => {
  const stopped = (cause?: Job['cause']) => run('a', 'interrupted', { ended: undefined, started: '2026-12-01T10:00:00Z', cause });

  it('gives no duration to an interrupted job without an end', () => {
    popover(one({ jobs: [stopped('lid')] }));
    expect(said('cmd-a')).toEqual({ fact: 'Stopped', sub: ['api, ', 'lid opened'] });
    lacks('days');
  });

  it('gives none in the window either', () => {
    win(one({ jobs: [stopped()] }), { tab: 'jobs' });
    has('api, Stopped');
    lacks('days');
  });

  it('strips every kind of escape, also from logs and details', () => {
    expect(stripAnsi('\x1b(B\x1b[mok \x1b7x\x1b8 \x1b=k\x1b> \x1b[?25ly \x1b]0;t\x07z')).toBe('ok x k y z');
    win(one({ extensions: [extension('disk-limit', 'installing', '\x1b[34m==>\x1b(B Downloading')] }), { tab: 'extensions' });
    expect(document.querySelector('.ext .log')!.textContent).toBe('==> Downloading');
    add(adding('installing', [item('orbstack', 'failed', { error: 'other', detail: '\x1b[31mError:\x1b[0m no space' })]));
    has('Error: no space');
    lacks('[31m');
  });

  it('says that the output of a finished job cannot be read, and asks again', async () => {
    vi.useFakeTimers();
    try {
      let reads = 0;
      win(one({ jobs: [run('a', 'failed')] }), { tab: 'jobs' }, { output: () => (reads++ ? { text: 'late' } : fail('connection')()) });
      await act(() => vi.advanceTimersByTimeAsync(10));
      expect(screen.getByRole('log').textContent).toBe('The connection to office dropped. Try again.');
      await act(() => vi.advanceTimersByTimeAsync(2000));
      expect(screen.getByRole('log').textContent).toBe('late');
      await act(() => vi.advanceTimersByTimeAsync(6000));
      expect(reads).toBe(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it('does not read the whole log aloud again and again', () => {
    win(one({ jobs: [run('a')] }), {}, { output: never });
    expect(screen.getByRole('log').getAttribute('aria-live')).toBe('off');
  });
});

describe('buttons that send once', () => {
  it('restarts Claude Desktop once', async () => {
    const s = state();
    const w = win({ ...s, claude: { ...s.claude, desktop: 'restart' } }, { view: 'claude' }, { restartDesktop: never });
    await click('Restart Claude');
    disabled('Restart Claude');
    expect(w.sent('restartDesktop')).toHaveLength(1);
  });

  it('still says a job started after the copy dialog was closed, or why not', async () => {
    let answer: (v: unknown) => void = () => {};
    let reject: (v: unknown) => void = () => {};
    const w = win(one({ jobs: [] }), {}, { startJob: () => new Promise((ok, no) => { answer = ok; reject = no; }) });
    const start = async () => {
      await click('New job');
      await type('Project folder', '~/code/api');
      await type('Command', 'make');
      await click('Start job');
      await click('Cancel');
    };
    await start();
    await act(async () => answer({ job: 'n1' }));
    has('Job started on office');
    await start();
    await act(async () => reject(new Error('The copy broke.')));
    has('The copy broke.');
    expect(w.sent('startJob')).toHaveLength(2);
  });
});
