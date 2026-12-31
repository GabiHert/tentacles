import { useState } from 'react';
import type { Mac, Stats } from '../api';
import { duration, gb, memorySize, size } from '../shared/format';

function facts(mac: Mac, s: Stats): [string, string][] {
  return [
    ['Lid', mac.lidClosed ? 'Closed' : 'Open'],
    ['Power', mac.onCharger ? 'Charger' : 'Battery'],
    ...(mac.connection ? [['Connection', { cable: 'Cable', wifi: 'Wi-Fi', network: 'Network' }[mac.connection]] as [string, string]] : []),
    ['Job disk', s.diskLimit ? `${gb(s.diskUsed)} of ${size(s.diskLimit)}` : `${size(s.diskUsed)}, no limit`],
    ['Up for', duration(s.uptimeSeconds)],
  ];
}

function Meter({ label, value, sub, history }: { label: string; value: string; sub: string; history: number[] }) {
  const step = 440 / Math.max(1, history.length - 1);
  const path = history.length ? 'M' + history.map((y, i) => `${(i * step).toFixed(1)} ${(96 - y * 0.96).toFixed(1)}`).join(' L') : '';
  return (
    <section className="meter">
      <div>
        <h2>{label}</h2>
        <span>{value}</span>
        <span>{sub}</span>
      </div>
      <svg role="img" aria-label={`${label}, last 10 minutes`} viewBox="0 0 440 96" preserveAspectRatio="none">
        <path d={path} vectorEffect="non-scaling-stroke" />
      </svg>
      <div>
        <span>10 min ago</span>
        <span>now</span>
      </div>
    </section>
  );
}

/** How busy the Mac is on one line, and its last 10 minutes when asked. */
export function Numbers({ mac, stats: s }: { mac: Mac; stats: Stats }) {
  const [open, setOpen] = useState(false);
  return (
    <section className="numbers">
      {open && (
        <div id="more-numbers">
          <div className="meters">
            <Meter label="CPU" value={`${Math.round(s.cpuPercent)}%`} sub={`of ${s.cores} cores`} history={s.cpuHistory ?? []} />
            <Meter label="Memory" value={size(s.memoryUsed)} sub={`of ${memorySize(s.memoryTotal)}`} history={s.memoryHistory ?? []} />
          </div>
          <dl className="facts">
            {facts(mac, s).map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}
          </dl>
        </div>
      )}
      <button type="button" className="txt" aria-expanded={open} aria-controls="more-numbers" onClick={() => setOpen(!open)}>
        <span>CPU {Math.round(s.cpuPercent)}%</span>
        <span>Memory {gb(s.memoryUsed)} of {memorySize(s.memoryTotal)}</span>
        <span>Disk {size(s.diskUsed)}</span>
        <span>{open ? 'Less' : 'More'}</span>
      </button>
    </section>
  );
}
