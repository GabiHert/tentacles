// Look and words of each mode, used by the popover and the window.
import type { Mac, State } from '../api';
import { clock, when } from './format';

export type Kind = 'working' | 'maintenance' | 'lid' | 'charger' | 'noanswer' | 'checking' | 'noguard' | 'outdated' | 'keychanged';

export interface Look {
  kind: Kind;
  label: string;
  why: string;
  /** The Mac reports numbers and jobs. */
  live: boolean;
  /** It takes jobs. */
  runs: boolean;
  title?: string;
  text?: string;
  action?: string;
  warn?: boolean;
}

export function kindOf(mac: Mac): Kind {
  if (mac.mode === 'stopped') return mac.lidClosed && !mac.onCharger ? 'charger' : 'lid';
  return mac.mode === 'unprotected' ? 'noguard' : mac.mode;
}

export function look(mac: Mac, state: Pick<State, 'now'>): Look {
  const kind = kindOf(mac);
  const seen = mac.lastSeen ? when(mac.lastSeen, state.now) : '';
  const until = mac.maintenanceUntil ? clock(mac.maintenanceUntil) : '';
  const off = { kind, live: false, runs: false };
  switch (kind) {
    case 'working':
      return { kind, label: 'working', why: 'Lid closed, on charger', live: true, runs: true };
    case 'maintenance':
      return {
        kind, label: 'maintenance', live: true, runs: true, warn: true,
        why: mac.lidClosed ? `Guard paused until ${until}` : `Lid open, paused until ${until}`,
        title: `Maintenance until ${until}`, text: 'Opening the lid stops nothing. The guard comes back on its own.',
      };
    case 'lid':
      return { kind, label: 'stopped', why: 'Lid open, in use by its owner', live: true, runs: false, title: 'Stopped: the lid is open', text: 'Its owner may be using it. Close the lid, on the charger, to send jobs.' };
    case 'charger':
      return { kind, label: 'stopped', why: 'Charger disconnected', live: true, runs: false, title: 'Stopped: the charger is out', text: 'Connect it to send jobs. Until then this Mac sleeps as usual.' };
    case 'noanswer':
      return {
        ...off, label: 'no answer', why: seen && `Last seen ${seen}`,
        title: seen ? `No answer since ${seen.replace(/^today at /, '')}` : 'No answer',
        text: 'It may be asleep, off the network or waiting for a password after a restart.', action: 'Try again',
      };
    case 'checking':
      return { ...off, label: 'checking', why: 'Connecting over SSH', title: 'Looking for this Mac', text: 'This takes up to 10 seconds.' };
    case 'noguard':
      return { ...off, label: 'unprotected', warn: true, why: 'The guard does not answer', title: 'The guard does not answer', text: 'This Mac is on, but nothing is watching its lid, so jobs are blocked.', action: 'Repair' };
    case 'outdated':
      return { ...off, label: 'needs update', warn: true, why: 'Its tentacles is older than this app', title: `${mac.alias} needs an update`, text: 'This app cannot read its jobs until then. It asks for the password of that Mac.', action: 'Update' };
    case 'keychanged':
      return { ...off, label: 'key changed', warn: true, why: 'This may not be the same Mac', title: `The key of ${mac.address} changed`, text: 'This happens when macOS was reinstalled there. It also happens when another computer is posing as that Mac. Ask its owner before going on.' };
  }
}

/** The class that colors a pill, a dot and a tentacle. */
export const tone = (kind: Kind) => `tone-${kind === 'charger' ? 'lid' : kind === 'outdated' || kind === 'keychanged' ? 'noguard' : kind}`;

/** A tentacle that reaches nothing is dotted. */
export const dotted = (kind: Kind) => !['working', 'maintenance', 'lid', 'charger'].includes(kind);
