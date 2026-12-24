// "Try again" for a Mac that does not answer sends one request at a time.
import { act } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { State } from './api';
import { Popover } from './popover/Popover';
import { bedroom, state } from './scenes/data';
import { click, disabled, mount } from './test/harness';
import { Window } from './window/Window';

const away = () => state({ macs: [bedroom({ default: true })] });

describe.each([
  ['popover', (s: State) => <Popover state={s} />],
  ['window', (s: State) => <Window state={s} />],
])('Try again in the %s', (_, view) => {
  it('waits for the answer before it can be pressed again', async () => {
    let answer: () => void = () => {};
    const w = mount(view, away(), { refresh: () => new Promise<void>((ok) => (answer = ok)) });
    await click('Try again');
    disabled('Try again');
    expect(w.sent('refresh')).toEqual([{ mac: 'bedroom' }]);
    await act(async () => answer());
    await click('Try again');
    expect(w.sent('refresh')).toHaveLength(2);
  });
});
