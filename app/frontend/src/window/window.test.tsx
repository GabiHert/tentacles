import { act, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { State } from '../api';
import { bedroom, extensions, job, jobs, office, outputs, state, studio } from '../scenes/data';
import { click, dialog, disabled, fail, has, lacks, mount, never, text, type } from '../test/harness';
import { Window } from './Window';

const idle = () => office({ jobs: jobs('succeeded') });
const base = (first = office(), more: Partial<State> = {}) => state({ macs: [first, studio(), bedroom()], ...more });
const output = { output: ({ job: name }: { job: string }) => ({ text: outputs[name] ?? '' }) };
const win = (s: State, handlers: Record<string, (i: any) => unknown> = {}) => mount((st) => <Window state={st} />, s, { ...output, ...handlers });

describe('jobs', () => {
  it('cancels, starts, cleans and brings files back', async () => {
    const w = win(base(), { startJob: () => ({ job: 'n1' }), pull: () => ({ folder: '~/code/api' }) });
    await click('Cancel');
    await click('Cancel job');
    expect(w.sent('cancelJob')).toEqual([{ mac: 'office', job: 'a1' }]);
    await w.update(base(office({ jobs: jobs('cancelled') })));
    has('Cancelled');
    await click('New job');
    disabled('Start job');
    await type('Project folder', '~/code/my-project');
    await type('Command', 'make');
    await click('Start job');
    expect(w.sent('startJob')).toEqual([{ mac: 'office', folder: '~/code/my-project', command: 'make' }]);
    has('Job started on office');
    await click('Jobs');
    await click('Clean finished jobs');
    await click('Cancel');
    await click(/go test/);
    has('want 200');
    await click('Bring files back');
    await click('Bring back');
    expect(w.sent('pull')).toEqual([{ mac: 'office', job: 'a3', folder: '~/code/api', path: 'dist' }]);
    has('dist is now in ~/code/api');
  });

  it('runs a job again, and cleans the finished ones', async () => {
    const w = mount((st) => <Window state={st} initial={{ tab: 'jobs' }} />, base(idle()), output);
    await click('Run again');
    has('New job on office');
    expect((screen.getByLabelText('Command') as HTMLInputElement).value).toBe('npm ci && npm test');
    expect((screen.getByLabelText('Project folder') as HTMLInputElement).value).toBe('~/code/my-project');
    await click('Cancel');
    // Run again is written on the Overview; the clean is on the Jobs tab.
    await click('Jobs');
    await click('Clean finished jobs');
    await click('Also delete project copies and their results');
    await click('Clean');
    expect(w.sent('cleanJobs')).toEqual([{ mac: 'office', projects: true }]);
    has('Finished jobs deleted');
    await click('Close');
    lacks('Finished jobs deleted');
  });

  it('will not clean while a job runs', async () => {
    mount((st) => <Window state={st} initial={{ tab: 'jobs' }} />, base(), output);
    await click('Clean finished jobs');
    disabled('Clean');
    has('Wait for the running job, or cancel it first.');
  });

  it('asks for the folder of a job that has none', async () => {
    const w = mount((st) => <Window state={st} initial={{ tab: 'jobs' }} />, base(office({ jobs: [job('a1', 'make', 'api', 'succeeded', 3, { folder: undefined })] })), output);
    await click('Run again');
    expect((screen.getByLabelText('Project folder') as HTMLInputElement).value).toBe('');
    await click('Cancel');
    await click('Bring files back');
    disabled('Bring back');
    await type('Project folder', '~/code/api');
    await click('Bring back');
    expect(w.sent('pull')).toEqual([{ mac: 'office', job: 'a1', folder: '~/code/api', path: 'dist' }]);
  });

  it('keeps the dialog and words the error when copying fails', async () => {
    win(base(idle()), { startJob: fail('connection') });
    await click('New job');
    await type('Project folder', '~/code/my-project');
    await type('Command', 'make');
    await click('Start job');
    has('The connection dropped while copying. Nothing was started.');
  });

  it('shows the copy under way', async () => {
    win(base(idle()), { startJob: never });
    await click('New job');
    await type('Project folder', '~/code/my-project');
    await type('Command', 'make');
    await click('Start job');
    has('Copying my-project to office');
    disabled('Start job');
  });

  it('says what is not there to bring back', async () => {
    mount((st) => <Window state={st} initial={{ tab: 'jobs' }} />, base(idle()), { ...output, pull: fail('missingpath') });
    await click('Bring files back');
    await click('Bring back');
    has('There is no dist in the copy of my-project on office.');
  });

  it('reads the output of the job on screen every 2 s while it runs', async () => {
    vi.useFakeTimers();
    try {
      const w = win(base(), { output: () => ({ text: '\x1b[32mPASS\x1b[0m one' }) });
      await act(() => vi.advanceTimersByTimeAsync(4100));
      expect(w.sent('output')).toHaveLength(3);
      expect(screen.getByRole('log').textContent).toBe('PASS one');
      await w.update(base(idle()));
      await act(() => vi.advanceTimersByTimeAsync(10));
      const read = w.sent('output').length;
      await act(() => vi.advanceTimersByTimeAsync(6000));
      expect(w.sent('output')).toHaveLength(read);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('a hidden window', () => {
  it('reads no output until it is on screen again', async () => {
    vi.useFakeTimers();
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
    try {
      const w = win(base());
      await act(() => vi.advanceTimersByTimeAsync(4100));
      expect(w.sent('output')).toHaveLength(0);
      hidden.mockReturnValue(false);
      await act(() => vi.advanceTimersByTimeAsync(2000));
      expect(w.sent('output')).toHaveLength(1);
    } finally {
      hidden.mockRestore();
      vi.useRealTimers();
    }
  });
});

describe('macs', () => {
  it('runs each extension action with its password', async () => {
    const w = win(base(idle()), { installExtension: never });
    await click('Extensions');
    expect(w.sent('checkExtensions')).toEqual([]);
    await click('Check now, OrbStack');
    await click('Install, Disk limit');
    disabled('Continue');
    has('Needed on office to install Disk limit. Used once and never saved.');
    await type('Password', 'x');
    await click('Continue');
    expect(w.sent('installExtension')).toEqual([{ mac: 'office', name: 'disk-limit', password: 'x' }]);
    await w.update(base(idle() && office({ jobs: jobs('succeeded'), extensions: extensions('ok', 'ok', 'fails', 'installing') })));
    expect(screen.queryByRole('dialog')).toBeNull();
    has('Installing Disk limit');
    await click('Install again, Claude Code');
    expect((screen.getByLabelText('Password') as HTMLInputElement).value).toBe('');
    await click('Cancel');
    expect(w.sent('checkExtensions').at(-1)).toEqual({ mac: 'office', name: 'orbstack' });
  });

  it('keeps the password dialog for a wrong password, emptied', async () => {
    mount((st) => <Window state={st} initial={{ tab: 'extensions' }} />, base(idle()), { installExtension: fail('password') });
    await click('Install, Disk limit');
    await type('Password', 'secret');
    await click('Continue');
    has('That password is not right for the user jobs.');
    expect((screen.getByLabelText('Password') as HTMLInputElement).value).toBe('');
  });

  it('creates an extension of your own', async () => {
    const w = mount((st) => <Window state={st} initial={{ tab: 'extensions' }} />, base(idle()), { createExtension: ({ name }) => (name === 'node' ? { file: 'node.sh' } : fail('badname')()) });
    await click('Create');
    await type('Name', 'Node 22');
    await click('Create', -1);
    has('Use lowercase letters, digits and dashes.');
    await type('Name', 'node');
    await click('Create', -1);
    expect(w.sent('createExtension').at(-1)).toEqual({ name: 'node' });
    has('Created node.sh. Edit it, then install it here.');
  });

  it('follows the other Macs through their modes', async () => {
    const w = win(base(idle()));
    await click(/^studio/);
    has('the lid is open');
    has('No jobs yet');
    disabled('New job');
    await click('Extensions');
    disabled('Install, OrbStack');
    await w.update(state({ macs: [idle(), studio({ mode: 'maintenance' }), bedroom()] }));
    await click('Install, OrbStack');
    await click('Cancel');
    await click('End maintenance');
    has('unsaved work');
    await click('End maintenance', -1);
    expect(w.sent('resume')).toEqual([{ mac: 'studio', confirmed: true }]);
    await click(/^bedroom/);
    has('Nothing to show yet');
    await click('Settings');
    has('when that Mac answers');
    await click('Overview');
    await click('Try again');
    expect(w.sent('refresh')).toEqual([{ mac: 'bedroom' }]);
  });

  it('repairs the guard with the password', async () => {
    const w = win(base(office({ mode: 'unprotected' })), { updateMac: never });
    await click('Repair');
    has('start the guard again');
    await type('Password', 'x');
    await click('Continue');
    expect(w.sent('updateMac')).toEqual([{ mac: 'office', password: 'x' }]);
  });

  it('updates an outdated Mac from its banner', async () => {
    win(base(office({ mode: 'outdated' })));
    has('office needs an update');
    disabled('New job');
    await click('Update');
    has('to update tentacles');
  });

  it('keeps the settings, and removes a Mac after asking', async () => {
    const s = base(idle());
    const w = mount((st) => <Window state={st} initial={{ tab: 'settings' }} />, s, { updateMac: never });
    await click('Check now');
    expect(w.sent('checkUpdate')).toEqual([{}]);
    await w.update({ ...s, app: { ...s.app, update: { state: 'new', latest: '0.5.1' } } });
    has('Version 0.5.1 is out');
    await click('Update');
    expect(w.sent('installUpdate')).toEqual([{}]);
    await w.update({ ...s, app: { ...s.app, version: '0.5.1', update: { state: 'updated' } } });
    has('Updated just now');
    await click('Install app updates automatically');
    await click('Open at login');
    await click('Tell me when a job ends');
    expect(w.sent('setSettings')).toEqual([{ autoUpdate: false }, { openAtLogin: false }, { notify: false }]);
    await click('Update office');
    await type('Password', 'x');
    await click('Continue');
    await w.update({ ...s, macs: [office({ jobs: jobs('succeeded'), versionState: 'updating' }), studio()] });
    has('Installing 0.5.0. The guard restarts in maintenance.');
    await w.update({ ...s, macs: [office({ jobs: jobs('succeeded'), versionState: 'current', version: '0.5.0' }), studio()] });
    has('Same version as this app');
    await click('Remove');
    await click('Remove', -1);
    expect(w.sent('removeMac')).toEqual([{ mac: 'office' }]);
  });

  it('opens the notification settings when macOS blocks them', async () => {
    const s = base();
    const w = mount((st) => <Window state={st} initial={{ tab: 'settings' }} />, { ...s, app: { ...s.app, settings: { ...s.app.settings, notifyBlocked: true } } });
    has('macOS is blocking notifications. Allow them in System Settings.');
    await click('Tell me when a job ends');
    expect(w.sent('openNotificationSettings')).toEqual([{}]);
    expect(w.sent('setSettings')).toEqual([]);
  });
});

describe('Claude and MCP', () => {
  const claude = (more: Partial<State['claude']> = {}) => {
    const s = base(idle());
    return { ...s, claude: { ...s.claude, ...more } };
  };

  it('connects, restarts, tests and disconnects the apps, and signs in on a Mac', async () => {
    const w = win(claude(), { testDesktop: () => ({ macs: 3 }), connectDesktop: () => ({}) });
    has('connected to 1 app');
    await click(/^Claude and MCP/);
    has('Only you can');
    await click('Connect, Claude Desktop');
    has('other servers in it stay as they are');
    await click('Connect', -1);
    await w.update(claude({ desktop: 'restart' }));
    has('Almost there');
    await click('Restart Claude');
    has('Claude Desktop can use your Macs');
    await w.update(claude({ desktop: 'on' }));
    has('connected to 2 apps');
    await click('Test');
    has('The MCP server answered with 3 Macs');
    await click('Disconnect, Claude Desktop');
    has('Removes only tentacles');
    await click('Disconnect', -1);
    has('Disconnected. Restart Claude Desktop to finish.');
    await w.update(claude());
    await click('Disconnect, Claude Code');
    await w.update(claude({ code: 'off' }));
    has('not connected');
    await click('Connect, Claude Code');
    has('Skill installed. New Claude Code sessions will use it.');
    await click('Show configuration');
    has('mcpServers');
    await click('Copy');
    has('Copied');
    await click('Close', 0);
    await click('Sign in, studio');
    disabled('Sign in');
    await type('Token', 'x');
    await click('Sign in', -1);
    expect(w.sent('signIn')).toEqual([{ mac: 'studio', token: 'x' }]);
    has('Claude can now ask studio');
    await click('Install, Claude Code on office');
    has('Software added to this Mac');
    expect(w.calls.map(([a]) => a).filter((a) => !['output', 'checkExtensions'].includes(a))).toEqual([
      'connectDesktop', 'restartDesktop', 'testDesktop', 'disconnectDesktop', 'disconnectCode', 'connectCode', 'copy', 'signIn',
    ]);
  });

  it('refuses a bad token', async () => {
    mount((st) => <Window state={st} initial={{ view: 'claude' }} />, claude(), { signIn: fail('badtoken') });
    await click('Sign in, studio');
    await type('Token', 'x');
    await click('Sign in', -1);
    has('Claude refused that token. Create another one and paste it whole.');
  });

  it('repairs, shows the file of, and looks again for an app', async () => {
    const w = mount((st) => <Window state={st} initial={{ view: 'claude' }} />, claude({ desktop: 'moved' }));
    await click('Repair');
    await w.update(claude({ desktop: 'bad' }));
    await click('Show file');
    await click('Try again');
    has('Connect Claude Desktop?');
    await click('Cancel');
    await w.update(claude({ desktop: 'missing' }));
    await click('Look again, Claude Desktop');
    expect(w.calls.map(([a]) => a)).toEqual(['connectDesktop', 'showDesktopConfig', 'lookForClaude']);
    has('Not installed on your Mac');
  });
});

describe('where the window goes', () => {
  it('follows show when its id changes', async () => {
    const w = win(base(idle()));
    await w.update(base(idle(), { show: { id: 1, view: 'mac', mac: 'office', tab: 'jobs', job: 'a3' } }));
    has('want 200');
    await w.update(base(idle(), { show: { id: 2, view: 'mac', mac: 'office', tab: 'jobs', job: 'a1', dialog: 'newjob' } }));
    expect((screen.getByLabelText('Command') as HTMLInputElement).value).toBe('npm ci && npm test');
    await w.update(base(office({ mode: 'unprotected' }), { show: { id: 3, view: 'mac', mac: 'office', tab: 'overview', dialog: 'repair' } }));
    has('start the guard again');
    await w.update(base(idle(), { show: { id: 4, view: 'claude' } }));
    has('Apps on your Mac');
    await w.update(base(idle(), { show: { id: 5, view: 'setup' } }));
    has('Reach the other Mac');
  });

  it('stays put when only the state changes', async () => {
    const show = { id: 1, view: 'claude' as const };
    const w = win(base(idle(), { show }));
    await click(/^office/);
    await w.update(base(idle(), { show, rev: 2 }));
    lacks('Apps on your Mac');
  });

  it('goes to the setup from Add a Mac, and back on Escape', async () => {
    win(base(idle()));
    await click('Add a Mac');
    has('Add a Mac, step 1 of 4');
    await act(async () => void document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })));
    expect(text()).not.toContain('step 1 of 4');
  });

  it('leaves step 1 of the setup by Cancel, back to where the person was', async () => {
    win(base(idle()));
    await click(/^Claude and MCP/);
    await click('Add a Mac');
    await click('Cancel');
    lacks('step 1 of 4');
    has('Apps on your Mac');
  });

  it('offers Cancel without a Mac only to someone who came from another view', async () => {
    const w = win(state({ macs: [] }));
    await click('Add a Mac');
    await click('Cancel');
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('No Macs yet');
    const fresh = win(state({ macs: [], show: { id: 1, view: 'setup' } }));
    expect(within(fresh.container).queryByRole('button', { name: 'Cancel' })).toBeNull();
    w.unmount();
  });

  it('says an update that did not finish', () => {
    const s = base(idle());
    mount((st) => <Window state={st} initial={{ tab: 'settings' }} />, { ...s, app: { ...s.app, update: { state: 'failed', latest: '0.5.1', error: 'other' } } });
    has('The update did not finish. You still have 0.5.0.');
    expect(screen.getByRole('button', { name: 'Try again' })).toBeTruthy();
  });

  it('offers the first Mac when there is none', () => {
    win(state({ macs: [] }));
    has('No Macs yet');
  });
});

describe('dialogs', () => {
  const key = async (k: string, shiftKey = false) => {
    const e = new KeyboardEvent('keydown', { key: k, shiftKey, bubbles: true, cancelable: true });
    await act(async () => void document.activeElement!.dispatchEvent(e));
    return e;
  };

  it('holds focus, closes on Escape and gives focus back', async () => {
    mount((st) => <Window state={st} initial={{ tab: 'settings' }} />, base(idle()), output);
    await click('Remove');
    const d = screen.getByRole('dialog');
    expect(d.getAttribute('aria-modal')).toBe('true');
    expect(document.activeElement).toBe(dialog().getByRole('button', { name: 'Cancel' }));
    await key('Tab', true);
    expect(document.activeElement).toBe(dialog().getByRole('button', { name: 'Remove' }));
    await key('Tab');
    expect(document.activeElement).toBe(dialog().getByRole('button', { name: 'Cancel' }));
    await key('Escape');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Remove' }));
  });

  it('writes a new job in the page: no modal, no focus trap, and Escape closes it', async () => {
    win(base(idle()));
    await click('New job');
    const d = screen.getByRole('dialog', { name: 'New job on office' });
    expect(d.getAttribute('aria-modal')).toBeNull();
    expect(d.closest('main')).toBeTruthy();
    expect(document.querySelector('.veil')).toBeNull();
    expect(document.activeElement).toBe(dialog().getByLabelText('Project folder'));
    // Start job is off, so Cancel is the last it can reach: Tab leaves from there.
    dialog().getByRole('button', { name: 'Cancel' }).focus();
    expect((await key('Tab')).defaultPrevented).toBe(false);
    await key('Escape');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'New job' }));
  });
});
