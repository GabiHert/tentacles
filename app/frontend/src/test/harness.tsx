// A screen over a fake `call`: actions are recorded, and each answers what the
// test says.
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import type { ReactElement } from 'react';
import { expect, vi } from 'vitest';
import { ApiError, type ErrorCode, type State } from '../api';
import { CallContext, type Call } from '../shared/context';

type Handler = (input: any) => unknown;

export function mount(view: (state: State) => ReactElement, state: State, handlers: Record<string, Handler> = {}) {
  const calls: [string, any][] = [];
  const call = vi.fn(async (action: string, input: unknown) => {
    calls.push([action, input]);
    return (await handlers[action]?.(input)) ?? {};
  }) as unknown as Call;
  const wrap = (s: State) => <CallContext.Provider value={call}>{view(s)}</CallContext.Provider>;
  const r = render(wrap(state));
  return {
    ...r,
    calls,
    /** The inputs of every call of one action. */
    sent: (action: string) => calls.filter(([a]) => a === action).map(([, i]) => i),
    update: (s: State) => act(async () => r.rerender(wrap(s))),
  };
}

export const fail = (code: ErrorCode, message = 'x') => () => Promise.reject(new ApiError(code, message));
export const never = () => new Promise(() => {});

const named = (name: string | RegExp) => [...screen.queryAllByRole('button', { name }), ...screen.queryAllByRole('link', { name })];

/** Clicks the nth button of that name; -1 is the last. */
export async function click(name: string | RegExp, nth = 0) {
  const b = named(name).at(nth) ?? screen.getByLabelText(name);
  expect(b, `button ${name}`).toBeTruthy();
  expect((b as HTMLButtonElement).disabled, `${name} is disabled`).toBeFalsy();
  await act(async () => {
    (b as HTMLElement).focus();
    fireEvent.click(b);
  });
}

export async function type(label: string | RegExp, value: string) {
  await act(async () => {
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  });
}

/** The commands of the rows on screen, one for each job drawn as an arm. */
export const commands = () => [...document.querySelectorAll('li.row .row-cmd')].map((e) => e.textContent);

/** What the row of a command says: its time or state, and the line under it,
 *  piece by piece, since the project and the reason are drawn apart. */
export function said(command: string): { fact: string | null; sub: (string | null)[] } {
  const row = [...document.querySelectorAll('li.row')].find((r) => r.querySelector('.row-cmd')?.textContent === command);
  expect(row, `the row of ${command}`).toBeTruthy();
  return { fact: row!.querySelector('.row-fact')!.textContent, sub: [...row!.querySelector('.row-sub')!.childNodes].map((n) => n.textContent) };
}

export const text = () => (document.body.textContent ?? '').replace(/\s+/g, ' ');
export const has = (t: string) => expect(text()).toContain(t);
export const lacks = (t: string) => expect(text()).not.toContain(t);
export const disabled = (name: string | RegExp, nth = -1) => expect((named(name).at(nth) as HTMLButtonElement).disabled, `${name} should be disabled`).toBe(true);
export const dialog = () => within(screen.getByRole('dialog'));
