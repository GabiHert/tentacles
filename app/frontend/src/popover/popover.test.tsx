import { act, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { bedroom, job, office, state, studio } from '../scenes/data';
import { click, disabled, fail, has, lacks, mount, said } from '../test/harness';
import { Popover } from './Popover';

const one = (first = job('a1', 'npm ci && npm test', 'my-project', 'running', 12)) => office({ jobs: [first] });
const base = (more = {}) => state({ macs: [one(), studio({ stats: undefined }), bedroom()], ...more });
const popover = (s: ReturnType<typeof state>, handlers = {}) => mount((st) => <Popover state={st} />, s, handlers);

describe('popover', () => {
  it('cancels a job after asking', async () => {
    const p = popover(base());
    await click('Cancel');
    has('Cancel this job? Its output is kept.');
    await click('Keep running');
    expect(said('npm ci && npm test').fact).toBe('Running for 12 min');
    expect(p.sent('cancelJob')).toEqual([]);
    await click('Cancel');
    await click('Cancel job');
    expect(p.sent('cancelJob')).toEqual([{ mac: 'office', job: 'a1' }]);
    await p.update(base({ macs: [one(job('a1', 'npm ci && npm test', 'my-project', 'cancelled', 12))] }));
    expect(said('npm ci && npm test')).toEqual({ fact: 'Cancelled', sub: ['my-project, ', 'after 12 min'] });
    has('Ready for a job.');
  });

  it('pauses, and asks before ending maintenance with the lid open', async () => {
    const p = popover(base());
    await click('Pause for 1 hour');
    await p.update(base({ macs: [office({ mode: 'maintenance' }), studio({ mode: 'maintenance', maintenanceUntil: undefined }), bedroom()] }));
    await click('End maintenance');
    await click(/^studio/);
    await click('End maintenance');
    has('unsaved work');
    await click('End it');
    await click(/^bedroom/);
    await click('Try again');
    expect(p.calls.filter(([a]) => ['pause', 'resume', 'refresh'].includes(a))).toEqual([
      ['pause', { mac: 'office' }], ['resume', { mac: 'office' }], ['resume', { mac: 'studio', confirmed: true }], ['refresh', { mac: 'bedroom' }],
    ]);
  });

  it('opens the window where each button says', async () => {
    const p = popover(base());
    await click('Settings');
    await click('Output');
    await click('Open tentacles');
    // It opens the Mac that is open here, and a Mac is added from the window.
    await click(/^studio/);
    await click('Open tentacles');
    expect(p.sent('openWindow')).toEqual([
      { view: 'mac', tab: 'settings' },
      { view: 'mac', mac: 'office', tab: 'jobs', job: 'a1' },
      { view: 'mac', mac: 'office', tab: 'overview' },
      { view: 'mac', mac: 'studio', tab: 'overview' },
    ]);
    expect(screen.queryByRole('button', { name: 'Add a Mac' })).toBeNull();
  });

  it('sends a repair to the window, which can ask for the password', async () => {
    const p = popover(base({ macs: [office({ mode: 'unprotected' })] }));
    await click('Repair');
    expect(p.sent('openWindow')).toEqual([{ view: 'mac', mac: 'office', tab: 'overview', dialog: 'repair' }]);
  });

  it('names an outdated Mac and a changed key, and blocks their jobs', async () => {
    const p = popover(base({ macs: [office({ mode: 'outdated' }), studio({ mode: 'keychanged' })] }));
    has('Needs update');
    has('Its tentacles is older than this app');
    lacks('npm ci');
    await click('Update');
    expect(p.sent('openWindow')).toEqual([{ view: 'mac', mac: 'office', tab: 'overview' }]);
    await click(/^studio/);
    has('Key changed');
    has('This may not be the same Mac');
  });

  it('updates the app', async () => {
    const s = base();
    const p = popover({ ...s, app: { ...s.app, update: { state: 'new', latest: '0.5.1' } } });
    has('Version 0.5.1 is out.');
    await click('Update');
    expect(p.sent('installUpdate')).toEqual([{}]);
    await p.update({ ...s, app: { ...s.app, update: { state: 'downloading', latest: '0.5.1' } } });
    has('Downloading version 0.5.1. The app restarts by itself.');
    await p.update({ ...s, app: { ...s.app, version: '0.5.1', update: { state: 'updated' } } });
    has('Updated to version 0.5.1.');
    await click('Close');
    lacks('Updated to');
  });

  it('says an update that did not finish, and tries it again', async () => {
    const s = base();
    const p = popover({ ...s, app: { ...s.app, update: { state: 'failed', latest: '0.5.1', error: 'other' } } });
    has('The update did not finish. You still have 0.5.0.');
    await click('Try again');
    expect(p.sent('installUpdate')).toEqual([{}]);
    // A check that found no network is only for whoever asked for it.
    await p.update({ ...s, app: { ...s.app, update: { state: 'failed', error: 'network' } } });
    lacks('did not finish');
  });

  it('says why an action failed', async () => {
    popover(base(), { pause: fail('connection') });
    await click('Pause for 1 hour');
    has('The connection to office dropped. Try again.');
  });

  it('words every way a job ends', async () => {
    const p = popover(base());
    for (const [j, fact, rest] of [
      [job('a1', 'x', 'my-project', 'succeeded', 14), 'Succeeded', 'in 14 min'],
      [job('a1', 'x', 'my-project', 'failed', 14), 'Failed', 'exit code 1 after 14 min'],
      [job('a1', 'x', 'my-project', 'interrupted', 12, { cause: 'lid' }), 'Stopped', 'lid opened after 12 min'],
      [job('a1', 'x', 'my-project', 'interrupted', 12, { cause: 'charger' }), 'Stopped', 'charger out after 12 min'],
      [job('a1', 'x', 'my-project', 'interrupted', 12), 'Stopped', 'after 12 min'],
    ] as const) {
      await p.update(base({ macs: [one(j)] }));
      expect(said('x')).toEqual({ fact, sub: ['my-project, ', rest] });
    }
  });

  it('opens the default Mac when the first one arrives', async () => {
    const p = popover(base({ macs: [] }));
    await p.update(base());
    has('Opening the lid stops everything at once.');
  });

  it('offers to add the first Mac', async () => {
    const p = popover(base({ macs: [] }));
    has('No Macs yet');
    await click('Add a Mac');
    expect(p.sent('openWindow')).toEqual([{ view: 'setup' }]);
    expect(p.sent('popoverHeight')).toEqual([{ height: 200 }]);
  });

  it('closes on Escape, and shows a checking Mac as busy', async () => {
    const p = popover(base({ macs: [office({ mode: 'checking' })] }));
    disabled('Checking');
    await act(async () => void document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })));
    expect(p.sent('closePopover')).toEqual([{}]);
  });

  it.each([[100, 200], [300, 300], [900, 640]])('reports a height that follows %i px of content, from 200 to 640', (content, height) => {
    const measured = vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(function (this: HTMLElement) {
      return this.parentElement?.className === 'pop-list' ? content : 0;
    });
    try {
      expect(popover(base()).sent('popoverHeight')).toEqual([{ height }]);
    } finally {
      measured.mockRestore();
    }
  });
});
