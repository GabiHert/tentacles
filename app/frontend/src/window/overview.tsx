import type { Mac, Stats } from '../api';
import { duration, gb, memorySize, size } from '../shared/format';

function facts(mac: Mac, live: boolean): [string, string][] {
  const s = mac.stats;
  const disk = !s ? 'Unknown' : s.diskLimit ? `${gb(s.diskUsed)} of ${size(s.diskLimit)}` : `${size(s.diskUsed)}, no limit`;
  return [
    ['Lid', live ? (mac.lidClosed ? 'Closed' : 'Open') : 'Unknown'],
    ['Power', live ? (mac.onCharger ? 'Charger' : 'Battery') : 'Unknown'],
    ['Job disk', live ? disk : 'Unknown'],
    ['Up for', live && s ? duration(s.uptimeSeconds) : 'Unknown'],
  ];
}

function Meter({ label, value, sub, history }: { label: string; value: string; sub: string; history: number[] }) {
  const step = 440 / Math.max(1, history.length - 1);
  const path = history.length ? 'M' + history.map((y, i) => `${(i * step).toFixed(1)} ${(96 - y * 0.96).toFixed(1)}`).join(' L') : '';
  return (
    <section className="card meter">
      <div>
        <h3>{label}</h3>
        <span>{value}</span>
        <span>{sub}</span>
      </div>
      <svg role="img" aria-label={`${label}, last 10 minutes`} viewBox="0 0 440 96" preserveAspectRatio="none">
        {path && <path className="area" d={`${path} L440 96 L0 96 Z`} />}
        <path className="stroke" d={path} vectorEffect="non-scaling-stroke" />
      </svg>
      <div>
        <span>10 min ago</span>
        <span>now</span>
      </div>
    </section>
  );
}

const meters = (s: Stats) => (
  <div className="meters">
    <Meter label="CPU" value={`${Math.round(s.cpuPercent)}%`} sub={`of ${s.cores} cores`} history={s.cpuHistory ?? []} />
    <Meter label="Memory" value={size(s.memoryUsed)} sub={`of ${memorySize(s.memoryTotal)}`} history={s.memoryHistory ?? []} />
  </div>
);

export function Numbers({ mac, live }: { mac: Mac; live: boolean }) {
  return (
    <>
      <div className="card facts">
        {facts(mac, live).map(([name, value]) => (
          <div key={name}>
            <div>{name}</div>
            <div>{value}</div>
          </div>
        ))}
      </div>
      {live && mac.stats && meters(mac.stats)}
    </>
  );
}
