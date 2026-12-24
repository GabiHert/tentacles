// Starting software the guard stopped: a check starts what it needs.
import { useRef, useState } from 'react';
import type { Extension, Mac } from '../api';
import { useCall } from './context';

const keyOf = (mac: Mac, name: string) => `${mac.alias}/${name}`;

export function useStart(macs: Mac[], failed: (error: unknown, mac: Mac) => void) {
  const call = useCall();
  const [sent, setSent] = useState<string[]>([]);
  // Stopped when last seen, so the check under way is a start.
  const stopped = useRef(new Set<string>());
  for (const mac of macs) {
    for (const e of mac.extensions) {
      if (e.state === 'stopped') stopped.current.add(keyOf(mac, e.name));
      else if (e.state !== 'checking') stopped.current.delete(keyOf(mac, e.name));
    }
  }

  return {
    starting: (mac: Mac, e: Extension) =>
      (e.state === 'stopped' && sent.includes(keyOf(mac, e.name))) || (e.state === 'checking' && stopped.current.has(keyOf(mac, e.name))),
    start: (mac: Mac, names: string[]) => {
      for (const name of names) {
        const key = keyOf(mac, name);
        setSent((all) => [...all, key]);
        call('checkExtensions', { mac: mac.alias, name })
          .catch((e) => failed(e, mac))
          .finally(() => setSent((all) => all.filter((k) => k !== key)));
      }
    },
  };
}

export type Start = ReturnType<typeof useStart>;

export const stoppedOn = (mac: Mac) => mac.extensions.filter((e) => e.state === 'stopped');
