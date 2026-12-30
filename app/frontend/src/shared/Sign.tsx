// A small sign for the state of a job or a Mac. Each has a shape of its own.
import type { CSSProperties } from 'react';
import type { Job } from '../api';
import type { Kind } from './modes';

const shapes = {
  dot: <circle cx="5" cy="5" r="4" fill="currentColor" />,
  ring: <circle cx="5" cy="5" r="3.2" />,
  pause: <path d="M3 1.2V8.800M7 1.2V8.800" strokeWidth="2.2" />,
  cross: <path d="M1.8 1.8L8.200 8.200M8.200 1.8L1.8 8.200" strokeWidth="1.8" />,
  check: <path d="M1.2 5.400L3.900 8L8.800 2.200" strokeWidth="1.7" />,
  dash: <path d="M1.2 5H8.800" strokeWidth="1.8" />,
  square: <path d="M1.500 1.500H8.500V8.500H1.500Z" fill="currentColor" stroke="none" />,
  alert: <path d="M5 .8L9.600 9.200H.4Z" fill="currentColor" stroke="none" />,
};
type Look = [keyof typeof shapes, 'run' | 'warn' | 'bad' | 'off'];

const ofJob: Record<Job['state'], Look> = {
  running: ['dot', 'run'], cancelling: ['ring', 'off'], paused: ['pause', 'warn'], waiting: ['ring', 'off'],
  succeeded: ['check', 'off'], failed: ['cross', 'bad'], interrupted: ['square', 'warn'], cancelled: ['dash', 'off'],
};
const ofMac: Record<Kind, Look> = {
  working: ['dot', 'run'], maintenance: ['pause', 'warn'], lid: ['square', 'off'], charger: ['square', 'off'],
  noanswer: ['ring', 'off'], checking: ['ring', 'off'], noguard: ['alert', 'warn'], outdated: ['alert', 'warn'], keychanged: ['alert', 'bad'],
};

export function Sign({ job, mac, style }: { job?: Job['state']; mac?: Kind; style?: CSSProperties }) {
  const [shape, color] = job ? ofJob[job] : ofMac[mac!];
  return (
    <svg className={`sign s-${color}`} style={style} aria-hidden="true" width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.5">
      {shapes[shape]}
    </svg>
  );
}
