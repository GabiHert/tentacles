// Container jobs look like any other, with their image after the project.
import { act, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Job, State } from './api';
import { Popover } from './popover/Popover';
import { job, office, queued, state, studio } from './scenes/data';
import { additions } from './scenes/scenes';
import { click, dialog, has, lacks, mount, text } from './test/harness';
import { Window, type WindowInitial } from './window/Window';

const long = 'registry.example.com/acme-team/builder:2.4';
const plain = () => job('a', 'make', 'api', 'running', 5);
const inNode = (more: Partial<Job> = {}) => ({ ...job('c', 'npm test', 'my-project', 'running', 12), image: 'node:22', ...more });
const waiting = () => ({ ...queued('w', 'waiting', 'memory is short', 1), image: long });
const one = (jobs: Job[]) => state({ macs: [office({ jobs, versionState: 'current' }), studio()] });
const popover = (s: State) => mount((x) => <Popover state={x} />, s);
const win = (s: State, initial: WindowInitial = {}, handlers = {}) => mount((x) => <Window state={x} initial={initial} />, s, handlers);

describe('the image after the project', () => {
  it('shows in the popover, for each way a job can be', async () => {
    const p = popover(one([inNode()]));
    has('my-project, node:22, running for 12 min');
    for (const [change, words] of [
      [{ state: 'succeeded', ended: inNode().started }, 'my-project, node:22, succeeded'],
      [{ state: 'failed', exitCode: 2, ended: inNode().started }, 'my-project, node:22, failed with exit code 2'],
      [{ state: 'paused', why: 'memory is short' }, 'my-project, node:22, paused: memory is short'],
    ] as const) {
      await p.update(one([inNode(change)]));
      has(words);
    }
  });

  it('shows on the Overview card and on the waiting line', () => {
    win(one([waiting(), inNode()]));
    has('my-project, node:22, Running for 12 min');
    has('api, builder:2.4, waiting: memory is short');
  });

  it('shows on the job card of the Jobs tab, while the table keeps the project alone', () => {
    win(one([inNode()]), { tab: 'jobs' });
    has('my-project, node:22, Running for 12 min');
    expect(document.querySelector('tbody td')!.textContent).toBe('my-project');
  });

  it('shortens a long name to its last part, with the whole of it as title', () => {
    popover(one([waiting()]));
    has('api, builder:2.4, waiting');
    lacks('registry.example.com');
    expect(screen.getByTitle(long).textContent).toBe('builder:2.4');
  });

  it('leaves a plain job as it was', () => {
    popover(one([plain()]));
    has('api, running for 5 min');
    expect(document.querySelector('.pop-result [title], .pop-result span')).toBeNull();
  });
});

describe('Run again', () => {
  const run = async (j: Job) => {
    const w = win(one([j]), { tab: 'jobs' }, { startJob: () => ({ job: 'n', state: 'running' }) });
    await click('Run again');
    return w;
  };
  const finished = (more: Partial<Job>) => ({ ...job('c', 'npm test', 'my-project', 'succeeded', 5), ...more });

  it('keeps the image, the memory and keep, and says the image', async () => {
    const w = await run(finished({ image: 'node:22', keep: true, memoryGB: 4 }));
    has('Runs in that folder, in a container of node:22');
    await click('Start job');
    expect(w.sent('startJob')).toStrictEqual([{ mac: 'office', folder: '~/code/my-project', command: 'npm test', image: 'node:22', keep: true, memoryGB: 4 }]);
  });

  it('shortens a long image there too', async () => {
    await run(finished({ image: long }));
    has('in a container of builder:2.4');
    expect(dialog().getByTitle(long).textContent).toBe('builder:2.4');
  });

  it('asks for a plain job exactly as before', async () => {
    const w = await run(finished({}));
    has('Runs in that folder, such as npm ci && npm test');
    lacks('container');
    await click('Start job');
    expect(w.sent('startJob')).toStrictEqual([{ mac: 'office', folder: '~/code/my-project', command: 'npm test' }]);
  });

  it('keeps them when a notification asks to run it again', async () => {
    const w = win(one([]), {}, { startJob: () => ({ job: 'n', state: 'running' }) });
    await w.update({ ...one([finished({ image: 'node:22' })]), show: { id: 1, view: 'mac', mac: 'office', tab: 'jobs', job: 'c', dialog: 'newjob' } });
    await click('Start job');
    expect(w.sent('startJob')[0]).toMatchObject({ image: 'node:22' });
  });

  it('gives New job no image', async () => {
    win(one([finished({ image: 'node:22' })]));
    await click('New job');
    lacks('in a container');
  });
});

describe('scenes of container jobs', () => {
  const words: Record<string, string> = {
    AddedWinContainer: 'my-project, node:22, Running for 12 min',
    AddedPopContainer: 'api, builder:2.4, waiting',
    AddedWinRunAgain: 'in a container of node:22',
  };

  it.each(Object.entries(words))('%s draws what it is named for', async (name, expected) => {
    render(additions.find((s) => s.name === name)!.render());
    await act(async () => {});
    expect(text()).toContain(expected);
  });
});
