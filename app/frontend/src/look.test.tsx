// The octopus and its arms: how many are drawn, which are new, the signs, the
// names, text cut in the middle and the new job written in the page.
import { act, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { Job, Mac, State } from './api';
import { Popover } from './popover/Popover';
import { job, mac, office, queued, state, stats, studio } from './scenes/data';
import { Mid } from './shared/Mid';
import { click, commands, dialog, has, lacks, mount, type } from './test/harness';
import { Window, type WindowInitial } from './window/Window';

const run = (name: string) => job(name, `make ${name}`, 'api', 'running', 5);
const jobs = (n: number) => Array.from({ length: n }, (_, i) => run(`j${i + 1}`));
const current = (list: Job[], more: Partial<Mac> = {}) => office({ jobs: list, versionState: 'current', version: '0.5.0', ...more });
const one = (list: Job[], more: Partial<Mac> = {}) => state({ macs: [current(list, more), studio()] });
const popover = (s: State) => mount((x) => <Popover state={x} />, s);
const win = (s: State, initial: WindowInitial = {}, handlers = {}) => mount((x) => <Window state={x} initial={initial} />, s, handlers);
const all = (selector: string) => [...document.querySelectorAll(selector)];
/** The arms that leave the head, and the ones that reach a row. */
const arms = () => ({ head: all('.arms-head .arm').length, rows: all('li.row .rail').length });

describe.each([0, 1, 8, 20])('a Mac with %i jobs', (n) => {
  it('draws five arms at most in the popover, and says how many more', async () => {
    const p = popover(one(jobs(n)));
    const drawn = Math.min(n, 5);
    expect(arms()).toEqual({ head: drawn, rows: drawn });
    expect(commands()).toHaveLength(drawn);
    if (n <= 5) return expect(screen.queryByRole('button', { name: /more$/ })).toBeNull();
    await click(`and ${n - 5} more`);
    expect(p.sent('openWindow')).toEqual([{ view: 'mac', mac: 'office', tab: 'jobs' }]);
  });

  it('draws eight arms at most in the window, and says how many more', async () => {
    win(one(jobs(n)));
    const drawn = Math.min(n, 8);
    expect(arms()).toEqual({ head: drawn, rows: drawn });
    expect(commands()).toHaveLength(drawn);
    if (!n) has('No jobs yet');
    if (n <= 8) return expect(screen.queryByRole('button', { name: /more$/ })).toBeNull();
    await click(`and ${n - 8} more`);
    expect(all('tbody tr')).toHaveLength(n);
  });
});

describe('a job that waits', () => {
  it('has an arm that has not reached the head', () => {
    popover(one([run('a'), queued('w', 'waiting', 'memory is short', 1)]));
    expect(arms()).toEqual({ head: 1, rows: 2 });
    expect(all('li.row .rail path.wait')).toHaveLength(1);
  });
});

describe.each([
  ['popover', popover],
  ['window', (s: State) => win(s)],
])('the arm of a job that arrives, in the %s', (_, show) => {
  const fresh = () => all('li.row.new .row-cmd').map((e) => e.textContent);
  const two = (first: Job[], second: Job[]) => state({ macs: [current(first), studio({ jobs: second, mode: 'working' })] });
  const other = async () => void (await click(/^studio/));

  it('is new, while the arms already there are not', async () => {
    const s = show(one([run('a')]));
    expect(fresh()).toEqual([]);
    await s.update({ ...one([run('b'), run('a')]), rev: 2 });
    expect(fresh()).toEqual(['make b']);
  });

  it('does not reach out when its Mac is opened for the first time, or again', async () => {
    show(two([run('a')], [run('s')]));
    await other();
    expect(commands()).toEqual(['make s']);
    expect(fresh()).toEqual([]);
    await click(/^office/);
    expect(fresh()).toEqual([]);
  });
});

const states: Job['state'][] = ['running', 'cancelling', 'paused', 'waiting', 'succeeded', 'failed', 'interrupted', 'cancelled'];
const inState = (s: Job['state']) => ({ ...run(s), state: s });

describe('a sign and a word', () => {
  it('for every state of a job, in the Jobs table', () => {
    win(one(states.map(inState)), { tab: 'jobs' });
    const rows = all('tbody tr');
    expect(rows.map((r) => r.querySelectorAll('svg.sign')).map((s) => s.length)).toEqual(states.map(() => 1));
    expect(rows.map((r) => r.querySelector('td:nth-child(3)')!.textContent)).toEqual(
      ['Running', 'Cancelling', 'Paused', 'Waiting', 'Succeeded', 'Failed, exit code 0', 'Stopped', 'Cancelled']);
  });

  it('for every state of a job, on its arm', async () => {
    const p = popover(one([inState('running')]));
    const facts = ['Running for 5 min', 'Cancelling', 'Paused', 'Waiting', 'Succeeded', 'Failed', 'Stopped', 'Cancelled'];
    for (const [i, s] of states.entries()) {
      await p.update(one([inState(s)]));
      expect(all('li.row > svg.sign'), s).toHaveLength(1);
      expect(document.querySelector('.row-fact')!.textContent).toBe(facts[i]);
    }
  });

  const macs: [string, Partial<Mac>][] = [
    ['Working', {}],
    ['Maintenance', { mode: 'maintenance' }],
    ['Stopped', { mode: 'stopped', lidClosed: false }],
    ['Stopped', { mode: 'stopped', onCharger: false }],
    ['No answer', { mode: 'noanswer' }],
    ['Checking', { mode: 'checking' }],
    ['Unprotected', { mode: 'unprotected' }],
    ['Needs update', { mode: 'outdated' }],
    ['Key changed', { mode: 'keychanged' }],
  ];
  const others = () => macs.map(([, more], i) => mac(`m${i}`, more));

  it('for every state of a Mac, in the sidebar and under the popover’s open Mac', () => {
    const s = state({ macs: [office(), ...others()] });
    win(s);
    const side = all('nav .side-item[title]').slice(1);
    expect(side.map((b) => b.querySelectorAll('svg.sign').length)).toEqual(macs.map(() => 1));
    expect(side.map((b) => b.lastElementChild!.textContent)).toEqual(macs.map(([word]) => word));
  });

  it('for every state of a Mac, among the popover’s other Macs', () => {
    popover(state({ macs: [office(), ...others()] }));
    const buttons = all('.pop-others button');
    expect(buttons.map((b) => b.querySelectorAll('svg.sign').length)).toEqual(macs.map(() => 1));
    expect(buttons.map((b) => b.lastElementChild!.textContent)).toEqual(macs.map(([word]) => word));
  });

  it('for the popover’s open Mac, unless it works: then the line under its jobs says so', async () => {
    const p = popover(state({ macs: [office()] }));
    expect(document.querySelector('.pop-state')).toBeNull();
    has('Lid closed, on charger. Opening the lid stops everything at once.');
    for (const [word, more] of macs.slice(1)) {
      await p.update(state({ macs: [office(more)] }));
      expect(document.querySelector('.pop-state svg.sign'), word).toBeTruthy();
      expect(document.querySelector('.pop-state')!.textContent).toBe(word);
    }
  });
});

describe.each([
  ['popover', popover],
  ['window', (s: State) => win(s)],
])('buttons of several jobs in the %s', (_, show) => {
  it('tell Output and Cancel of each apart', () => {
    show(one(jobs(3)));
    const names = all('.row-acts button').map((b) => b.getAttribute('aria-label') ?? b.textContent);
    expect(names).toEqual(['Output, make j1', 'Cancel, make j1', 'Output, make j2', 'Cancel, make j2', 'Output, make j3', 'Cancel, make j3']);
  });
});

describe('text cut in the middle', () => {
  const long = 'pnpm turbo run build --filter=storefront-web --concurrency=4';
  /** A box 200 px wide, and 8 px for each letter. */
  const measure = () => [
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(200),
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.textContent!.length * 8;
    }),
  ];

  it('gives VoiceOver all of it, and shows all of it on hover', () => {
    const spies = measure();
    try {
      render(<button type="button"><Mid text={long} /></button>);
      const shown = document.querySelector('[data-shown]')!;
      expect(shown.textContent).toContain('…');
      expect(shown.textContent!.length).toBeLessThanOrEqual(25);
      expect(shown.getAttribute('aria-hidden')).toBe('true');
      expect(document.querySelector('.vh')!.textContent).toBe(long);
      expect(screen.getByRole('button', { name: long })).toBeTruthy();
      expect(screen.getByTitle(long)).toBeTruthy();
    } finally {
      spies.forEach((s) => s.mockRestore());
    }
  });

  it('leaves what fits alone', () => {
    const spies = measure();
    try {
      render(<Mid text="make" />);
      const shown = document.querySelector('[data-shown]')!;
      expect(shown.textContent).toBe('make');
      expect(shown.hasAttribute('aria-hidden')).toBe(false);
      expect(document.querySelector('.vh, [title]')).toBeNull();
    } finally {
      spies.forEach((s) => s.mockRestore());
    }
  });
});

describe('a half-written new job', () => {
  const two = () => state({ macs: [current(jobs(9)), studio()] });
  const write = async () => {
    await click('New job');
    await type('Command', 'make all');
  };
  const overview = () => screen.getByRole('button', { name: 'Overview' }).getAttribute('aria-pressed');

  it.each([
    ['the Jobs tab', ['Jobs']],
    ['the Settings tab', ['Settings']],
    ['another Mac', [/^studio/]],
    ['Claude and MCP', [/^Claude and MCP/]],
    ['the output of a job', ['Output, make j1']],
    ['the jobs that have no arm', ['and 1 more']],
  ])('is left unwritten for %s', async (_, way) => {
    win(two());
    await write();
    for (const name of way) await click(name);
    expect(screen.queryByRole('dialog')).toBeNull();
    await click(/^office/);
    await click('Overview');
    expect(screen.queryByRole('dialog')).toBeNull();
    await click('New job');
    expect((screen.getByLabelText('Command') as HTMLInputElement).value).toBe('');
  });

  it('is left unwritten for adding a Mac', async () => {
    win(two());
    await write();
    await click('Add a Mac');
    await click('Cancel');
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('keeps what was typed while the state changes', async () => {
    const w = win(two());
    await write();
    await w.update({ ...two(), rev: 2 });
    expect((screen.getByLabelText('Command') as HTMLInputElement).value).toBe('make all');
  });

  it('is written on the Overview when Run again asks for it from the Jobs tab', async () => {
    win(one([job('d', 'make docs', 'api', 'succeeded', 5)]), { tab: 'jobs' });
    await click('Run again');
    expect(overview()).toBe('true');
    expect(screen.getByRole('dialog').getAttribute('aria-modal')).toBeNull();
    expect((dialog().getByLabelText('Command') as HTMLInputElement).value).toBe('make docs');
  });
});

describe('the Mac’s numbers', () => {
  it('are on one line, with the charts and facts under More', async () => {
    win(one(jobs(1), { stats: stats(true) }));
    has('CPU 72%');
    has('Memory 5.1 of 8 GB');
    has('Disk 11 GB');
    lacks('Up for');
    await click(/More$/);
    for (const t of ['10 min ago', 'of 8 cores', 'Lid', 'Closed', 'Power', 'Charger', 'Job disk', '11 GB, no limit', 'Up for', '2 days, 4 hours']) has(t);
    await click(/Less$/);
    lacks('Up for');
  });

  it('leave the address to the sidebar’s title and to Settings', async () => {
    win(one(jobs(1)));
    expect(screen.getByRole('button', { name: /^office/ }).getAttribute('title')).toBe('jobs@office-mac.local');
    lacks('jobs@office-mac.local');
    await click('Settings');
    has('jobs@office-mac.local');
  });
});

describe('nothing is lost', () => {
  const same = (name: string) => job(name, 'make', 'api', 'running', 3);

  it('tells apart the buttons of two jobs with the same command', () => {
    mount((s) => <Popover state={s} />, state({ macs: [office({ jobs: [same('a'), same('b')] })] }));
    expect(screen.getAllByRole('button', { name: /^Cancel, make/ }).map((b) => b.getAttribute('aria-label'))).toEqual(['Cancel, make, 1 of 2', 'Cancel, make, 2 of 2']);
  });

  it('has the full image name on a row', () => {
    mount((s) => <Popover state={s} />, state({ macs: [office({ jobs: [{ ...same('a'), image: 'registry.example.com/team/builder:2.4' }] })] }));
    expect(screen.getByTitle('registry.example.com/team/builder:2.4').textContent).toBe('api, builder:2.4');
  });

  it('keeps the newest finished job on the Overview while the others only wait', async () => {
    const w = mount((s) => <Window state={s} />, state({ macs: [office({ jobs: [queued('w', 'waiting', 'x'), job('d', 'make done', 'api', 'succeeded', 5)] })] }), { output: () => ({ text: 'its output' }) });
    await act(async () => {});
    has('make done');
    has('its output');
    expect(w.sent('output')).toEqual([expect.objectContaining({ job: 'd' })]);
  });

  it('gives a half-written new job back after another question', async () => {
    mount((s) => <Window state={s} />, state({ macs: [office({ jobs: [same('a')] })] }), { output: () => ({ text: '' }) });
    await click('New job');
    await type('Command', 'npm test');
    await click('Cancel', 0);
    has('Cancel this job?');
    await click('Keep running');
    expect((screen.getByLabelText('Command') as HTMLInputElement).value).toBe('npm test');
  });

  it('stays on the same output when another job arrives, and says which jobs have none', async () => {
    const w = mount((s) => <Window state={s} />, state({ macs: [office({ jobs: [same('a')] })] }), { output: ({ job: j }: { job: string }) => ({ text: `output of ${j}` }) });
    await act(async () => {});
    await w.update(state({ macs: [office({ jobs: [queued('w', 'waiting', 'x'), { ...run('b'), command: 'npm start' }, same('a')] })] }));
    has('output of a');
    lacks('output of b');
    expect(screen.queryByRole('button', { name: 'Output, npm start' })).not.toBeNull();
    expect(screen.queryByRole('button', { name: 'Output, cmd-w' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Cancel, cmd-w' })).not.toBeNull();
  });
});

describe('at work', () => {
  const pulses = () => all('.pulse').length;

  it('pulses along the arms of running jobs only, and rests when none runs', async () => {
    const p = popover(one([run('a'), run('b'), queued('p', 'paused', 'memory is short'), queued('w', 'waiting', 'x')]));
    expect(all('.arms.working')).toHaveLength(1);
    expect(pulses()).toBe(2);
    expect(all('.pulse').map((e) => (e as HTMLElement).dataset.row)).toEqual(['0', '1']);
    await p.update(one([queued('p', 'paused', 'memory is short')]));
    expect(all('.arms.working, .pulse')).toHaveLength(0);
    await p.update(one([]));
    expect(all('.arms.working, .pulse')).toHaveLength(0);
  });
});

describe('an arm that reaches out', () => {
  it('goes on when the row is drawn again, and never starts over', async () => {
    const p = popover(one([run('a')]));
    await p.update(one([run('b'), run('a')]));
    const arriving = () => all('li.row.new').map((e) => e.querySelector('.row-cmd')!.textContent);
    expect(arriving()).toEqual(['make b']);
    const row = all('li.row.new')[0];
    await p.update({ ...one([run('b'), run('a')]), rev: 9 });
    expect(arriving()).toEqual(['make b']);
    expect(all('li.row.new')[0]).toBe(row);
  });

  it('reaches out only once, also when its row moves in the list', async () => {
    const p = popover(one([run('a')]));
    await p.update(one([run('b'), run('a')]));
    act(() => void fireEvent.animationEnd(all('li.row.new')[0]!));
    expect(all('li.row.new')).toHaveLength(0);
    await p.update(one([queued('b', 'paused', 'memory is short'), run('a')]));
    expect(all('li.row.new')).toHaveLength(0);
  });
});

describe('the connection', () => {
  it.each([['cable', 'Cable'], ['wifi', 'Wi-Fi'], ['network', 'Network']] as const)('is in the numbers: %s', async (connection, words) => {
    win(one([], { connection }));
    lacks('Connection');
    await click(/More$/);
    has('Connection');
    has(words);
  });

  it('is said in the popover when it is a cable', () => {
    popover(one([], { connection: 'cable' }));
    has('Lid closed, on charger, by cable. Ready for a job.');
  });

  it('says that a cable makes no network', () => {
    popover({ ...one([], { connection: 'wifi' }), uselessCable: true });
    has('The cable between the Macs makes no network. Use a Thunderbolt cable.');
    has('Lid closed, on charger. Ready for a job.');
  });
});
