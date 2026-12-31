// A Mac drawn as an octopus at work: its head beside the name, and an arm for
// each job. The waiting ones share a dotted line that has not reached the head.
import { useEffect, useLayoutEffect, useRef, type CSSProperties, type ReactNode } from 'react';
import type { Job } from '../api';
import { duration, secondsBetween } from './format';
import { canCancel, isLive } from './jobs';
import { Mid } from './Mid';
import { Head, Octo } from './Octo';
import { imageOf } from './Project';
import { Sign } from './Sign';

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
  const at = (i: number) => size / 2 + ((lines - 1) / 2 - Math.min(i, held)) * step;
  const tint = (job: Job) => (job.state === 'running' ? 's-run' : job.state === 'paused' ? 's-warn' : 's-off');

  // While a job runs, a pulse goes from the head along its arm. An arm is drawn
  // in pieces, one in each row it passes, so each piece knows how far down it is.
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const top = box.current!.getBoundingClientRect().top + size;
    for (const el of box.current!.querySelectorAll<HTMLElement>('.flow')) {
      el.style.setProperty('--at', `${Math.round(el.getBoundingClientRect().top - top)}px`);
    }
  });
  const flows = (job: Job) => (job.state === 'running' ? ' flow' : '');
  // Arms side by side do not pulse in step.
  const beat = (i: number) => ({ '--beat': `${(i * 47) % 140}px` }) as CSSProperties;

  // An arm reaches out only for a job that came while this was on screen.
  const seen = useRef<Set<string>>();
  const fresh = (job: Job) => !!seen.current && !seen.current.has(`${name}/${job.name}`);
  useEffect(() => { seen.current = new Set([...(seen.current ?? []), ...jobs.map((j) => `${name}/${j.name}`)]); });

  // With several rows, each button says which job it is for, also when two run the same command.
  const named = (word: string, job: Job) => {
    if (jobs.length < 2) return undefined;
    const same = jobs.filter((j) => j.command === job.command);
    return `${word}, ${job.command}${same.length > 1 ? `, ${same.indexOf(job) + 1} of ${same.length}` : ''}`;
  };
  return (
    <div ref={box} className={`arms${large ? ' large' : ''}${armed.some((j) => j.state === 'running') ? ' working' : ''}`} style={{ '--x': `${x}px` } as CSSProperties}>
      <div className="arms-head">
        {armed.map((job, i) => holds(job) && <i key={job.name} className={`arm ${tint(job)}${flows(job)}`} style={{ left: at(i), top: size * 0.8, bottom: 0, ...beat(i) }} />)}
        {armed.length ? <Head size={size} working={armed.some((j) => j.state === 'running')} /> : <Octo size={large ? 56 : 36} off={!on} />}
        <div>{children}</div>
      </div>
      {jobs.length > 0 && (
        <ul className="arms" aria-label={`Jobs on ${name}`} style={{ '--x': `${x}px` } as CSSProperties}>
          {jobs.map((job, i) => {
            const w = words(job, now);
            const mine = armed.includes(job);
            const from = i === held && held > 0 ? -pad - 6 : 0;
            return (
              <li key={job.name} style={{ paddingBlock: pad }} className={`row${chosen === job.name ? ' chosen' : ''}${fresh(job) ? ' new' : ''}`}>
                {armed.slice(i + 1).map((later, k) => holds(later) && <i key={later.name} className={`arm ${tint(later)}${flows(later)}`} style={{ left: at(i + 1 + k), ...beat(i + 1 + k) }} />)}
                {mine && !holds(job) && i < armed.length - 1 && <i className={`arm wait ${tint(job)}`} style={{ left: at(i), top: y - 7 }} />}
                {mine && (
                  <svg className={`rail ${tint(job)}`} aria-hidden="true" width={x} height={y + 6}>
                    <path className={holds(job) ? undefined : 'wait'} d={`M${at(i)} ${from}V${y - 7}L${at(i) + 7} ${y}H${x - 20}`} />
                    {flows(job) && <path className="flow pulse" style={beat(i)} d={`M${at(i)} ${from}V${y - 7}L${at(i) + 7} ${y}H${x - 20}`} />}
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
      {more > 0 && <button type="button" className="txt arms-more" onClick={showMore}>and {more} more</button>}
    </div>
  );
}
