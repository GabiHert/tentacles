// A Mac drawn as an octopus at work: its head beside the name, and an arm for
// each job. The waiting ones share a dotted line that has not reached the head.
import { useEffect, useRef, type CSSProperties, type ReactNode } from 'react';
import type { Job } from '../api';
import { duration, secondsBetween } from './format';
import { canCancel, isLive } from './jobs';
import { Mid } from './Mid';
import { Head, Octo } from './Octo';
import { imageOf } from './Project';
import { Sign } from './Sign';
import { usePulses } from './usePulses';

/** How a job goes: a word or its time, and what there is to say about it. */
export function words(job: Job, now: string): { fact: string; said?: string; color?: string; rest: string } {
  const end = job.ended ?? (isLive(job) ? now : undefined);
  const time = end && job.started ? duration(secondsBetween(job.started, end)) : '';
  const after = time && ` after ${time}`;
  switch (job.state) {
    case 'running': return { fact: time, said: 'Running for ', rest: '' };
    case 'cancelling': return { fact: 'Cancelling', rest: '' };
    case 'paused': return { fact: 'Paused', color: 'c-warn', rest: job.why ?? '' };
    case 'waiting': return { fact: 'Waiting', rest: job.why ?? '' };
    case 'cancelled': return { fact: 'Cancelled', rest: after.trim() };
    case 'succeeded': return { fact: 'Succeeded', rest: time && `in ${time}` };
    case 'failed': return { fact: 'Failed', color: 'c-bad', rest: `exit code ${job.exitCode}${after}` };
    case 'interrupted': return {
      fact: 'Stopped', color: 'c-warn',
      rest: ((job.cause === 'lid' ? 'lid opened' : job.cause === 'charger' ? 'charger out' : '') + after).trim(),
    };
  }
}

/** An arm on its way to a row further down. Drawn as its last stretch is, so both look equally thick on any screen. */
function Line({ className, at, from = 0 }: { className: string; at: number; from?: number }) {
  const left = Math.floor(at) - 1;
  return <svg className={`arm ${className}`} aria-hidden="true" style={{ left, top: from, height: `calc(100% - ${from}px)` }}><line x1={at - left} x2={at - left} y1="0" y2="100%" /></svg>;
}

interface Props {
  name: string;
  /** Beside or under the name. */
  children?: ReactNode;
  /** The Mac works or is paused: otherwise its octopus is grey and has no jobs in hand. */
  on: boolean;
  jobs: Job[];
  now: string;
  /** How many live jobs are not drawn. */
  more?: number;
  showMore?: () => void;
  /** In the window it is larger. */
  large?: boolean;
  chosen?: string;
  choose: (job: string) => void;
  output: (job: Job) => void;
  cancel: (job: Job) => void;
  /** Drawn under a job's row. */
  under?: (job: Job) => ReactNode;
}

export function Arms({ name, children, on, jobs, now, more = 0, showMore, large, chosen, choose, output, cancel, under }: Props) {
  const size = large ? 46 : 28;
  const x = large ? 88 : 54;
  const pad = large ? 12 : 6;
  const y = pad + 10; // the middle of a row's first line
  const armed = on ? jobs.filter(isLive) : [];
  const holds = (job: Job) => job.state !== 'waiting';
  const held = armed.filter(holds).length;
  const lines = held + (armed.length > held ? 1 : 0);
  const step = Math.min(large ? 9 : 6, (size - 8) / Math.max(1, lines - 1));
  // The first row takes the arm on the right and the last ones that on the left, so none cross.
  // On whole pixels of a Retina screen, or its pieces would not look equally thick.
  const at = (i: number) => Math.round((size / 2 + ((lines - 1) / 2 - Math.min(i, held)) * step - 0.75) * 2) / 2 + 0.75;
  const tint = (job: Job) => (job.state === 'running' ? 's-run' : job.state === 'paused' ? 's-warn' : 's-off');

  const box = useRef<HTMLDivElement>(null);
  const runs = armed.flatMap((job, i) => (job.state === 'running' ? [{ job, i }] : []));
  usePulses(box, size, y);

  // An arm reaches out only for a job that came while this was on screen.
  // Decided once for each job, so that drawing again does not cut it short.
  const shown = useRef(false);
  const arrived = useRef(new Map<string, boolean>());
  const fresh = (job: Job) => {
    if (!arrived.current.has(job.name)) arrived.current.set(job.name, shown.current);
    return arrived.current.get(job.name)!;
  };
  useEffect(() => { shown.current = true; }, []);
  // Once is enough: a row that moves in the list must not reach out again.
  const settle = (job: Job, row: HTMLElement) => {
    arrived.current.set(job.name, false);
    row.classList.remove('new');
  };

  // With several rows, each button says which job it is for, also when two run the same command.
  const named = (word: string, job: Job) => {
    if (jobs.length < 2) return undefined;
    const same = jobs.filter((j) => j.command === job.command);
    return `${word}, ${job.command}${same.length > 1 ? `, ${same.indexOf(job) + 1} of ${same.length}` : ''}`;
  };
  return (
    <div ref={box} className={`arms${large ? ' large' : ''}${runs.length ? ' working' : ''}`} style={{ '--x': `${x}px` } as CSSProperties}>
      <div className="arms-head">
        {armed.map((job, i) => holds(job) && <Line key={job.name} className={tint(job)} at={at(i)} from={Math.round(size * 0.8)} />)}
        {armed.length ? <Head size={size} /> : <Octo size={large ? 56 : 36} off={!on} />}
        <div>{children}</div>
      </div>
      {jobs.length > 0 && (
        <ul className="arms" aria-label={`Jobs on ${name}`} style={{ '--x': `${x}px` } as CSSProperties}>
          {jobs.map((job, i) => {
            const w = words(job, now);
            const mine = armed.includes(job);
            const from = i === held && held > 0 ? -pad - 6 : 0;
            return (
              <li key={job.name} onAnimationEnd={(e) => settle(job, e.currentTarget)} style={{ paddingBlock: pad }} className={`row${chosen === job.name ? ' chosen' : ''}${fresh(job) ? ' new' : ''}`}>
                {armed.slice(i + 1).map((later, k) => holds(later) && <Line key={later.name} className={tint(later)} at={at(i + 1 + k)} />)}
                {mine && !holds(job) && i < armed.length - 1 && <Line className={`wait ${tint(job)}`} at={at(i)} from={y - 7} />}
                {mine && (
                  <svg className={`rail ${tint(job)}`} aria-hidden="true" width={x} height={y + 6}>
                    <path className={holds(job) ? undefined : 'wait'} d={`M${at(i)} ${from}V${y - 7}L${at(i) + 7} ${y}H${x - 20}`} />
                  </svg>
                )}
                <Sign job={job.state} style={{ left: x - 19, top: y - 5 }} />
                <div className="row-top">
                  <button type="button" className="row-cmd" aria-pressed={chosen === job.name} onClick={() => choose(job.name)}><Mid text={job.command} mono /></button>
                  <span className={`row-fact ${w.color ?? ''}`}>{w.said && <span className="vh">{w.said}</span>}{w.fact}</span>
                  <span className="row-acts">
                    {holds(job) && <button type="button" className="txt" aria-label={named('Output', job)} onClick={() => output(job)}>Output</button>}
                    {canCancel(job) && <button type="button" className="txt" aria-label={named('Cancel', job)} onClick={() => cancel(job)}>Cancel</button>}
                  </span>
                </div>
                <div className="row-sub">
                  {(job.image || !w.rest) && <Mid text={job.project + imageOf(job)} title={job.image?.includes('/') ? job.image : undefined} />}
                  {w.rest && <>{!job.image && `${job.project}, `}<span className={isLive(job) ? w.color : undefined}>{w.rest}</span></>}
                </div>
                {under?.(job)}
              </li>
            );
          })}
        </ul>
      )}
      {runs.map(({ job, i }) => (
        <div key={job.name} className="pulse" aria-hidden="true" data-row={i} data-from={at(i)} data-to={x - 20}>
          <i className="lane down"><b /></i>
          <i className="lane across"><b /></i>
        </div>
      ))}
      {more > 0 && <button type="button" className="txt arms-more" onClick={showMore}>and {more} more</button>}
    </div>
  );
}
