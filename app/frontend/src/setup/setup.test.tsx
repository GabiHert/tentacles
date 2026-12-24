import { screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { Setup as SetupState, State } from '../api';
import { bedroom, office, setup, state, studio } from '../scenes/data';
import { click, disabled, fail, has, lacks, mount, never, type } from '../test/harness';
import { Setup } from './Setup';

const s = (step?: SetupState) => state({ macs: [office(), studio(), bedroom()], setup: step });
const item = (id: string, st: SetupState['items'][number]['state'], more = {}) => ({ id, state: st, ...more });
const view = (first: State, handlers = {}) => {
  const done = vi.fn();
  return { done, ...mount((st) => <Setup state={st} onDone={done} />, first, handlers) };
};

describe('adding a Mac', () => {
  it('goes from the address to a ready Mac', async () => {
    const answers = [fail('badaddress'), fail('taken'), fail('badname'), never, () => ({})];
    const w = view(s(), { setupConnect: () => answers.shift()!(), setupPrepare: never });
    await type('Address', 'nope');
    await type('Name it', 'den');
    await click('Connect');
    has('Write it as user@mac.local');
    await type('Address', 'me@mac.local');
    await type('Name it', 'studio');
    await click('Connect');
    has('You already have a Mac called studio');
    await click('Connect');
    has('Use lowercase letters, digits, - and _');
    await type('Name it', 'den');
    await click('Connect');
    disabled('Connecting');
    await click('Stop');
    await click('Connect');
    expect(w.sent('setupConnect').at(-1)).toEqual({ address: 'me@mac.local', alias: 'den' });

    const den = { alias: 'den', user: 'me', address: 'mac.local' };
    await w.update(s(setup('verify', den)));
    has('mac.local answered for the first time');
    disabled('Trust and prepare');
    await click('Back');
    expect(w.sent('setupStop')).toHaveLength(2);
    await w.update(s(setup('verify', den)));
    await type('Password of the user me', 'x');
    await click('Trust and prepare');
    expect(w.sent('setupPrepare')).toEqual([{ password: 'x' }]);
    await w.update(s(setup('preparing', { ...den, items: [item('key', 'done'), item('access', 'working'), item('guard', 'waiting')] })));
    has('Preparing den');
    has('Let that key in, and turn off password login for me');
    await w.update(s(setup('software', den)));
    has('Add software, if your jobs need it');
    await click(/^OrbStack/);
    await click('Install and finish');
    expect(w.sent('setupInstall')).toEqual([{ extensions: ['disk-limit'] }]);
    await w.update(s(setup('installing', { ...den, items: [item('disk-limit', 'working')] })));
    has('Disk limit');
    await w.update(s(setup('done', { ...den, items: [item('key', 'done'), item('access', 'done'), item('guard', 'done'), item('disk-limit', 'done')] })));
    has('den is ready');
    has('Disk limit works');
    await click('Done');
    expect(w.sent('setupFinish')).toEqual([{}]);
    expect(w.done).toHaveBeenCalledWith('mac', 'den');
  });

  it('can connect Claude Desktop at the end', async () => {
    const w = view(s(setup('done')));
    await click('Connect Claude Desktop');
    expect(w.sent('setupFinish')).toEqual([{}]);
    expect(w.done).toHaveBeenCalledWith('claude', 'office');
  });

  it('words a refused password, and a user who is no administrator', async () => {
    const answers = [fail('password'), fail('notadmin')];
    view(s(setup('verify')), { setupPrepare: () => answers.shift()!() });
    await type('Password of the user jobs', 'x');
    await click('Trust and prepare');
    has('That password was refused');
    expect((screen.getByLabelText('Password of the user jobs') as HTMLInputElement).value).toBe('');
    await type('Password of the user jobs', 'x');
    await click('Trust and prepare');
    has('jobs is not an administrator there');
  });

  it('words a Mac that does not answer and a changed key', async () => {
    const w = view(s(), { setupConnect: fail('unreachable') });
    await type('Address', 'jobs@office-mac.local');
    await type('Name it', 'office2');
    await click('Connect');
    has('office-mac.local did not answer');
    has('Try again');
    await w.update(s(setup('changed')));
    has('The key of office-mac.local changed');
    await click('Use another address');
    expect(w.sent('setupStop')).toEqual([{}]);
  });

  it('shows a key this Mac already trusts, with its fingerprint', () => {
    view(s(setup('verify', { known: true })));
    has('office-mac.local answered with the key you already trust');
    has('SHA256:[KEY FINGERPRINT OF THAT MAC]');
  });

  it('tries a failed step again', async () => {
    const w = view(s(setup('preparing', { items: [item('key', 'done'), item('access', 'done'), item('guard', 'failed', { error: 'connection' })] })));
    has('The connection dropped. What is done stays, and trying again is safe.');
    await click('Try again');
    expect(w.sent('setupPrepare')).toEqual([{ password: '' }]);
  });

  it('can finish without the software that failed', async () => {
    const items = [item('orbstack', 'done'), item('disk-limit', 'failed', { error: 'space', detail: 'Only 18 GB free. 30 GB are needed, to leave 10 GB for the owner.' })];
    const w = view(s(setup('installing', { items })));
    has('Only 18 GB free.');
    await click('Try again');
    expect(w.sent('setupInstall')).toEqual([{ extensions: ['orbstack', 'disk-limit'] }]);
    await click('Finish without it');
    has('office is ready');
    has('OrbStack works');
    lacks('Disk limit works');
  });
});
