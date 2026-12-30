// Software the guard stopped, a lid the screen did not know was open, and the
// names and landmarks a screen reader goes by.
import { act, render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Extension, ExtensionState, State } from './api';
import { Popover } from './popover/Popover';
import { extension, job, office, setup, state, studio } from './scenes/data';
import { additions, scenes } from './scenes/scenes';
import { click, fail, has, lacks, mount, never, text } from './test/harness';
import { Window, type WindowInitial } from './window/Window';

const software = (orbstack: ExtensionState, disk: ExtensionState = 'ok', log?: string): Extension[] => [extension('orbstack', orbstack, log), extension('disk-limit', disk)];
const one = (more: Parameters<typeof office>[0]) => state({ macs: [office({ jobs: [], ...more }), studio()] });
const popover = (s: State, handlers = {}) => mount((x) => <Popover state={x} />, s, handlers);
const win = (s: State, initial: WindowInitial = {}, handlers = {}) => mount((x) => <Window state={x} initial={initial} />, s, handlers);
const button = (name: string) => screen.queryByRole('button', { name }) as HTMLButtonElement | null;

describe('software the guard stopped', () => {
  it('says so on the Extensions tab, and starts it again', async () => {
    let answer = () => {};
    const w = win(one({ extensions: software('stopped') }), { tab: 'extensions' }, { checkExtensions: () => new Promise((done) => { answer = () => done({}); }) });
    has('Stopped');
    expect(w.sent('checkExtensions')).toEqual([]);
    await click('Start again, OrbStack');
    expect(w.sent('checkExtensions')).toEqual([{ mac: 'office', name: 'orbstack' }]);
    has('Starting');
    expect(button('Start again, OrbStack')!.disabled).toBe(true);
    await w.update(one({ extensions: software('checking') }));
    has('Starting');
    lacks('Checking');
    // It did not start: the row says why, and offers it again.
    await w.update(one({ extensions: software('stopped', 'ok', 'no daemon') }));
    await act(async () => answer());
    has('Stopped');
    has('no daemon');
    lacks('Starting');
  });

  it('still says "Checking" for a check that did not start from stopped', () => {
    win(one({ extensions: software('checking') }), { tab: 'extensions' });
    has('Checking');
    lacks('Starting');
  });

  it('checks only what was never checked when the tab opens', () => {
    const w = win(one({ extensions: [extension('orbstack', 'unknown'), extension('claude-code', 'stopped'), extension('disk-limit', 'ok'), extension('ollama', 'unknown')] }), { tab: 'extensions' });
    expect(w.sent('checkExtensions')).toEqual([{ mac: 'office', name: 'orbstack' }, { mac: 'office', name: 'ollama' }]);
  });

  it('warns on the Overview while the Mac takes jobs, after the banner of the mode', async () => {
    const w = win(one({ mode: 'maintenance', extensions: software('stopped') }), {}, { checkExtensions: never });
    has('OrbStack is not running on office');
    has('The guard stopped it with everything else. Jobs that need it will fail.');
    expect(text().indexOf('Maintenance until')).toBeLessThan(text().indexOf('OrbStack is not running'));
    await click('Start again');
    expect(w.sent('checkExtensions')).toEqual([{ mac: 'office', name: 'orbstack' }]);
    expect(button('Start again')!.disabled).toBe(true);
  });

  it('counts them when there are two, and starts both', async () => {
    const w = win(one({ extensions: software('stopped', 'stopped') }));
    has('2 extensions are not running on office');
    await click('Start again');
    expect(w.sent('checkExtensions')).toEqual([{ mac: 'office', name: 'orbstack' }, { mac: 'office', name: 'disk-limit' }]);
  });

  it('keeps quiet about it while the Mac takes no jobs', () => {
    win(one({ mode: 'stopped', lidClosed: false, extensions: software('stopped') }));
    lacks('is not running');
    popover(one({ mode: 'stopped', lidClosed: false, extensions: software('stopped') }));
    lacks('is not running');
  });

  it('says it in the popover, beside what the lid does, with a way to start it', async () => {
    const p = popover(one({ jobs: [job('a1', 'make', 'api', 'running', 3)], extensions: software('stopped') }), { checkExtensions: never });
    has('OrbStack is not running. Jobs that need it will fail.');
    has('Opening the lid stops everything at once.');
    await click('Start again');
    expect(p.sent('checkExtensions')).toEqual([{ mac: 'office', name: 'orbstack' }]);
    expect(button('Start again')!.disabled).toBe(true);
  });

  it('counts two in the popover too', () => {
    popover(one({ extensions: software('stopped', 'stopped') }));
    has('2 extensions are not running. Jobs that need them will fail.');
  });
});

describe('ending maintenance', () => {
  const paused = (lidClosed: boolean) => one({ mode: 'maintenance', lidClosed });
  const question = 'Ending maintenance closes';
  const windowQuestion = 'The lid of office is open.';
  /** Answers as the service does when the lid turns out to be open. */
  const lidOpen = { resume: (i: { confirmed?: boolean }) => (i.confirmed ? {} : fail('lidopen')()) };

  it('confirms only after the question, when the screen knows the lid is open', async () => {
    const p = popover(paused(false));
    await click('End maintenance');
    expect(p.sent('resume')).toEqual([]);
    await click('End it');
    expect(p.sent('resume')).toEqual([{ mac: 'office', confirmed: true }]);
  });

  it('asks in the popover when the lid turned out to be open', async () => {
    const p = popover(paused(true), lidOpen);
    await click('End maintenance');
    expect(p.sent('resume')).toEqual([{ mac: 'office' }]);
    has(question);
    await p.update({ ...paused(true), rev: 2 });
    has(question);
    await click('End it');
    expect(p.sent('resume')).toEqual([{ mac: 'office' }, { mac: 'office', confirmed: true }]);
  });

  it('asks in the window when the lid turned out to be open', async () => {
    const w = win(paused(true), {}, lidOpen);
    await click('End maintenance');
    has(windowQuestion);
    await click('End maintenance', -1);
    expect(w.sent('resume')).toEqual([{ mac: 'office' }, { mac: 'office', confirmed: true }]);
  });

  it('confirms nothing when the question is refused or maintenance ended', async () => {
    const p = popover(paused(true), lidOpen);
    await click('End maintenance');
    await click('Not now');
    await click('End maintenance');
    await p.update(one({ mode: 'working' }));
    lacks(question);
    expect(p.sent('resume')).toEqual([{ mac: 'office' }, { mac: 'office' }]);
    p.unmount();
    const w = win(paused(true), {}, lidOpen);
    await click('End maintenance');
    await w.update(one({ mode: 'working' }));
    lacks(windowQuestion);
  });
});

describe('names a screen reader can tell apart', () => {
  it('names each extension button with its extension, and shows the same words', async () => {
    win(one({ extensions: [extension('orbstack', 'ok'), extension('disk-limit', 'none'), extension('claude-code', 'fails')] }), { tab: 'extensions' });
    expect(button('Check now, OrbStack')!.textContent).toBe('Check now');
    expect(button('Install, Disk limit')!.textContent).toBe('Install');
    expect(button('Install again, Claude Code')!.textContent).toBe('Install again');
  });

  it('names each button of the Claude page with its row', () => {
    const s = state();
    win({ ...s, claude: { ...s.claude, desktop: 'off', code: 'off' } }, { view: 'claude' });
    expect(button('Connect, Claude Desktop')!.textContent).toBe('Connect');
    expect(button('Connect, Claude Code')!.textContent).toBe('Connect');
    expect(button('Sign in, studio')!.textContent).toBe('Sign in');
    expect(button('Install, Claude Code on office')!.textContent).toBe('Install');
  });

  const all = [...scenes, ...additions].filter((s) => s.name !== 'Controls');

  it.each(all)('$name has one main landmark and no jump in its headings', async (scene) => {
    const { container } = render(scene.render());
    await act(async () => {});
    expect(within(container).queryAllByRole('main')).toHaveLength(1);
    const levels = [...container.querySelectorAll('h1,h2,h3,h4')].map((h) => Number(h.tagName[1]));
    levels.forEach((level, i) => expect(level - (levels[i - 1] ?? 1), `${levels}`).toBeLessThanOrEqual(1));
  });
});

describe('scenes added to the design', () => {
  const words: Record<string, string> = {
    AddedWinStopped: 'OrbStack is not running on office',
    AddedExtStopped: 'Start again',
    AddedPopStopped: 'OrbStack is not running. Jobs that need it will fail.',
  };

  it('draws the three places of stopped software', async () => {
    const drawn = additions.filter((s) => s.name in words);
    expect(drawn).toHaveLength(3);
    for (const scene of drawn) {
      const { container, unmount } = render(scene.render());
      await act(async () => {});
      expect(container.textContent).toContain(words[scene.name]);
      unmount();
    }
  });
});
