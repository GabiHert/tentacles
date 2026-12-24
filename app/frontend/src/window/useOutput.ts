import { useEffect, useState } from 'react';
import { useCall } from '../shared/context';
import { errorText } from '../shared/errors';
import type { QueueJob } from '../shared/jobs';
import { stripAnsi } from '../shared/format';

/** The output of the job on screen, read every 2 s while it runs. */
export function useOutput(mac: string, job: QueueJob | undefined): string {
  const call = useCall();
  const [read, setRead] = useState({ key: '', text: '', error: '' });
  const name = job?.name;
  const state = job?.state;
  const key = `${mac}/${name}`;

  useEffect(() => {
    if (!name) return;
    let over = false;
    let timer: ReturnType<typeof setTimeout>;
    const next = () => {
      const later = () => {
        if (!over) timer = setTimeout(next, 2000);
      };
      // A closed window is not on screen: wait until it is again.
      if (document.hidden) return later();
      call('output', { mac, job: name }).then((r) => {
        if (over) return;
        setRead({ key, text: stripAnsi(r.text ?? ''), error: '' });
        if (state === 'running' || state === 'cancelling') later();
      }, (e) => {
        if (over) return;
        // What was already read stays.
        setRead((r) => ({ key, text: r.key === key ? r.text : '', error: errorText(e, { mac }) }));
        later();
      });
    };
    next();
    return () => {
      over = true;
      clearTimeout(timer);
    };
  }, [call, mac, name, state]);

  return read.key === key ? read.text || read.error : '';
}
