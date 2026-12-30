// Several jobs on one Mac: what runs, what is paused and what waits its turn.
import { act, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Job, State } from './api';
import { Popover } from './popover/Popover';
import { job, office, queued, state, studio } from './scenes/data';
import { additions, scenes } from './scenes/scenes';
import { click, commands, fail, has, lacks, mount, said, text, type } from './test/harness';
import { Window, type WindowInitial } from './window/Window';

const run = (name: string, minutes = 5) => job(name, `cmd-${name}`, 'api', 'running', minutes);
const paused = (name: string) => queued(name, 'paused', 'memory is short');
const waits = (name: string, at = 1) => queued(name, 'waiting', 'needs 2 GB of memory and 1 GB is free', at);
const done = (name: string) => job(name, `cmd-${name}`, 'api', 'succeeded', 5);
const one = (jobs: Job[], more = {}) => state({ macs: [office({ jobs, versionState: 'current', version: '0.5.0', ...more }), studio()] });
const popover = (s: State, handlers = {}) => mount((x) => <Popover state={x} />, s, handlers);
const win = (s: State, initial: WindowInitial = {}, handlers = {}) => mount((x) => <Window state={x} initial={initial} />, s, { output: ({ job: j }: { job: string }) => ({ text: `output of ${j}` }), ...handlers });
const button = (name: string) => screen.queryByRole('button', { name }) as HTMLButtonElement | null;
const why = 'needs 2 GB of memory and 1 GB is free';

describe('popover', () => {
  it('lists running, then paused, then waiting in the order they queued, five at most', async () => {
    const p = popover(one([waits('w4', 0.2), waits('w3', 0.5), waits('w2', 1), waits('w1', 9), paused('p'), done('d'), run('r1'), run('r2')]));
    expect(commands()).toEqual(['cmd-r1', 'cmd-r2', 'cmd-p', 'cmd-w1', 'cmd-w2']);
    has('and 2 more');
    await click('and 2 more');
    expect(p.sent('openWindow')).toEqual([{ view: 'mac', mac: 'office', tab: 'jobs' }]);
  });

  it('words a paused and a waiting job with why', () => {
    popover(one([paused('p'), waits('w')]));
    expect(said('cmd-p')).toEqual({ fact: 'Paused', sub: ['api, ', 'memory is short'] });
    expect(said('cmd-w')).toEqual({ fact: 'Waiting', sub: ['api, ', why] });
    lacks('NaN');
  });

  it('cancels the job of the row, after asking', async () => {
    const p = popover(one([run('r1'), waits('w')]));
    await click('Cancel, cmd-w');
    has('Cancel this job? It has not started. It leaves the queue.');
    await click('Cancel job');
    expect(p.sent('cancelJob')).toEqual([{ mac: 'office', job: 'w' }]);
    await click('Output, cmd-r1');
    expect(p.sent('openWindow')).toEqual([{ view: 'mac', mac: 'office', tab: 'jobs', job: 'r1' }]);
  });

  it('keeps the question while a waiting job starts, and drops it when the job ends', async () => {
    const p = popover(one([waits('w'), run('r')]));
    await click('Cancel, cmd-w');
    await p.update(one([run('w'), run('r')]));
    has('Cancel this job?');
    await p.update(one([done('w'), run('r')]));
    lacks('Cancel this job?');
  });

  it('shows the one live job though a newer one is finished, with plain button names', () => {
    popover(one([done('d'), run('r')]));
    expect(commands()).toEqual(['cmd-r']);
    expect(button('Cancel')).toBeTruthy();
    expect(button('Output')).toBeTruthy();
    lacks('more');
  });
});

describe('overview', () => {
  const overview = () => one([waits('w'), paused('p'), run('r'), done('d')]);

  it('draws an arm for each live job, and one output: of the first under way, or of the chosen row', async () => {
    const w = win(overview());
    await act(async () => {});
    expect(commands()).toEqual(['cmd-r', 'cmd-p', 'cmd-w']);
    expect([...document.querySelectorAll('.jobcard h2')].map((e) => e.textContent)).toEqual(['Output of cmd-r']);
    has('output of r');
    lacks('output of p');
    expect(said('cmd-p')).toEqual({ fact: 'Paused', sub: ['api, ', 'memory is short'] });
    await click('cmd-p');
    has('output of p');
    lacks('output of r');
    expect(w.sent('output').map((i) => i.job)).toEqual(['r', 'p']);
  });

  it('gives each waiting job a row with why and Cancel', async () => {
    const w = win(overview());
    expect(said('cmd-w')).toEqual({ fact: 'Waiting', sub: ['api, ', why] });
    await click('Cancel, cmd-w');
    has('Cancel this job?');
    await click('Cancel job');
    expect(w.sent('cancelJob')).toEqual([{ mac: 'office', job: 'w' }]);
  });

  it('names the buttons of each row with its job', async () => {
    const w = win(overview());
    await click('Cancel, cmd-p');
    await click('Cancel job');
    expect(w.sent('cancelJob')).toEqual([{ mac: 'office', job: 'p' }]);
  });

  it('keeps the newest finished job, with its output, when jobs only wait', async () => {
    win(one([waits('w'), done('d')]));
    await act(async () => {});
    expect(commands()).toEqual(['cmd-w', 'cmd-d']);
    expect(document.querySelector('.jobcard h2')?.textContent).toBe('Output of cmd-d');
    has('output of d');
    lacks('No jobs yet');
  });

  it('shows only the waiting lines when nothing else is there', () => {
    win(one([waits('w')]));
    expect(document.querySelector('.jobcard')).toBeNull();
    lacks('No jobs yet');
    has('cmd-w');
  });

  it('takes a new job while one runs', async () => {
    const w = win(one([run('r')]), {}, { startJob: () => ({ job: 'n', state: 'running' }) });
    await click('New job');
    await type('Project folder', '~/code/api');
    await type('Command', 'make');
    await click('Start job');
    expect(w.sent('startJob')).toHaveLength(1);
    has('Job started on office');
  });

  it('says when the new job has to wait, and why', async () => {
    win(one([run('r')]), {}, { startJob: () => ({ job: 'n', state: 'waiting', why: 'needs 2 GB of memory and 1 GB is free' }) });
    await click('New job');
    await type('Project folder', '~/code/api');
    await type('Command', 'make');
    await click('Start job');
    has('Job waiting on office: needs 2 GB of memory and 1 GB is free');
    lacks('Job started');
  });

  it('shows the message that came with a busy answer', async () => {
    win(one([]), {}, { startJob: fail('busy', 'The app is about to restart with a new version.') });
    await click('New job');
    await type('Project folder', '~/code/api');
    await type('Command', 'make');
    await click('Start job');
    has('The app is about to restart with a new version.');
    lacks('A job is already running');
  });
});

describe('jobs tab', () => {
  it('says Running, Paused and Waiting, and why under the chosen command', async () => {
    win(one([waits('w'), paused('p'), run('r')]), { tab: 'jobs' });
    expect([...document.querySelectorAll('tbody td:nth-child(3)')].map((e) => e.textContent)).toEqual(['Waiting', 'Paused', 'Running']);
    expect([...document.querySelectorAll('tbody td:nth-child(4)')].map((e) => e.textContent)).toEqual(['', '12 min', '5 min']);
    has('api, Waiting: needs 2 GB of memory and 1 GB is free');
    expect(screen.queryByRole('log')).toBeNull();
    await click('cmd-p');
    has('api, Paused: memory is short');
    expect(button('Cancel job')).toBeTruthy();
    expect(button('Bring files back')).toBeNull();
    lacks('NaN');
  });

  it('cancels a waiting job from its card', async () => {
    const w = win(one([waits('w')]), { tab: 'jobs' });
    await click('Cancel job');
    await click('Cancel job', -1);
    expect(w.sent('cancelJob')).toEqual([{ mac: 'office', job: 'w' }]);
    expect(w.sent('output')).toEqual([]);
  });
});

describe('cleaning and cancelling with a queue', () => {
  const live = () => [done('d'), waits('w'), run('r')];
  const clean = () => screen.getByRole('button', { name: 'Clean' }) as HTMLButtonElement;

  it('cleans the finished ones while jobs are live on a current Mac', async () => {
    const w = win(one(live()), { tab: 'jobs' });
    await click('Clean finished jobs');
    lacks('Wait for the running job');
    await click('Clean');
    expect(w.sent('cleanJobs')).toEqual([{ mac: 'office', projects: false }]);
  });

  it('still waits for the running job on an older Mac', async () => {
    win(one(live(), { versionState: 'old', version: '0.4.0' }), { tab: 'jobs' });
    await click('Clean finished jobs');
    has('Wait for the running job, or cancel it first.');
    expect(clean().disabled).toBe(true);
  });

  it('asks about a waiting job as one that never started', async () => {
    const w = win(one(live()));
    await click('Cancel, cmd-w');
    has('It has not started. It leaves the queue.');
    lacks('It stops now');
    await w.update(one([done('d'), run('w'), run('r')]));
    has('It stops now. Its output and files stay on office.');
    lacks('has not started');
  });

  it('asks the same in the popover', async () => {
    popover(one(live()));
    await click('Cancel, cmd-w');
    has('Cancel this job? It has not started. It leaves the queue.');
    lacks('Its output is kept.');
    await click('Keep running');
    await click('Cancel, cmd-r');
    has('Cancel this job? Its output is kept.');
  });
});

describe('scenes of the queue', () => {
  const words: Record<string, string> = {
    AddedWinQueue: 'api, needs 2 GB of memory and 1 GB is free',
    AddedWinPaused: 'api, memory is short',
    AddedPopQueue: 'api, needs 2 GB',
    AddedPopPaused: 'api, memory is short',
    AddedPopMore: 'npm run lint',
    AddedPopEight: 'and 3 more',
    AddedWinMore: 'Waiting',
    AddedWinWaits: 'Job waiting on office: needs 2 GB',
  };

  it.each(Object.entries(words))('%s draws what it is named for', async (name, expected) => {
    const scene = additions.find((s) => s.name === name)!;
    render(scene.render());
    await act(async () => {});
    expect(text()).toContain(expected);
  });
});

describe('accessible names', () => {
  it.each([...scenes, ...additions])('start with the words on the button in $name', async (scene) => {
    const { container } = render(scene.render());
    await act(async () => {});
    for (const b of container.querySelectorAll('button[aria-label]')) {
      const seen = b.textContent!.trim();
      if (seen) expect(b.getAttribute('aria-label')!.startsWith(seen), `"${b.getAttribute('aria-label')}" for "${seen}"`).toBe(true);
    }
  });
});
