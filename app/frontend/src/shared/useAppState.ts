import { useEffect, useState } from 'react';
import { getState, type State } from '../api';

/** The state, asked for again as soon as it answers, with a pause after an error. */
export function useAppState(read: typeof getState = getState): State | undefined {
  const [state, setState] = useState<State>();
  useEffect(() => {
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    let rev = -1;
    const next = () => {
      read(rev, abort.signal).then(
        (s) => {
          if (abort.signal.aborted) return;
          if (s.rev !== rev) setState(s);
          rev = s.rev;
          next();
        },
        () => {
          // A restarted app counts from the start again.
          rev = -1;
          if (!abort.signal.aborted) timer = setTimeout(next, 1000);
        },
      );
    };
    next();
    return () => {
      abort.abort();
      clearTimeout(timer);
    };
  }, [read]);
  return state;
}
