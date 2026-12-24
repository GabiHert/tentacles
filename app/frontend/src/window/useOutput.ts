import { useEffect, useState } from 'react';
import type { Job } from '../api';
import { useCall } from '../shared/context';
import { stripAnsi } from '../shared/format';

/** The output of the job on screen, read every 2 s while it runs. */
export function useOutput(mac: string, job: Job | undefined): string {
  const call = useCall();
  const [read, setRead] = useState({ key: '', text: '' });
  const name = job?.name;
  const state = job?.state;
  const key = `${mac}/${name}`;

  useEffect(() => {
    if (!name) return;
    let over = false;
    let timer: ReturnType<typeof setTimeout>;
    const next = () => {
      const again = () => {
        if (!over && (state === 'running' || state === 'cancelling')) timer = setTimeout(next, 2000);
      };
      // A closed window is not on screen: wait until it is again.
      if (document.hidden) return void (timer = setTimeout(next, 2000));
      call('output', { mac, job: name }).then((r) => {
        if (over) return;
        setRead({ key, text: stripAnsi(r.text ?? '') });
        again();
      }, again);
    };
    next();
    return () => {
      over = true;
      clearTimeout(timer);
    };
  }, [call, mac, name, state]);

  return read.key === key ? read.text : '';
}
