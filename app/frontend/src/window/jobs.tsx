import { useId, useLayoutEffect, useRef } from 'react';
import type { Job, Mac } from '../api';
import { duration, secondsBetween } from '../shared/format';
import { Mid } from '../shared/Mid';
import { Project } from '../shared/Project';
import { Sign } from '../shared/Sign';
import { canCancel, isLive } from '../shared/jobs';
import { useOutput } from './useOutput';

/** How a job went, in the words of the card and the table. */
export function outcome(job: Job): { result: string; color: string; before: string } {
  switch (job.state) {
    case 'running': return { result: 'Running', color: 'c-ink', before: 'for' };
    case 'cancelling': return { result: 'Cancelling', color: 'c-mute', before: 'after' };
    case 'paused': return { result: 'Paused', color: 'c-warn', before: 'after' };
    case 'waiting': return { result: 'Waiting', color: 'c-mute', before: '' };
    case 'cancelled': return { result: 'Cancelled', color: 'c-mute', before: 'after' };
    case 'succeeded': return { result: 'Succeeded', color: 'c-ink', before: 'in' };
    case 'failed': return { result: `Failed, exit code ${job.exitCode}`, color: 'c-bad', before: 'after' };
    case 'interrupted': return {
      result: job.cause === 'lid' ? 'Stopped, lid opened' : job.cause === 'charger' ? 'Stopped, charger out' : 'Stopped',
      color: 'c-warn', before: 'after',
    };
  }
}

/** Empty while it waits, or when it stopped and nothing says when. */
function took(job: Job, now: string): string {
  const end = job.ended ?? (isLive(job) ? now : undefined);
  return end && job.started ? duration(secondsBetween(job.started, end)) : '';
}

/** `page` when it is all the page has, so its title is the page's. */
export function Nothing({ title, text, page }: { title: string; text: string; page?: boolean }) {
  const Title = page ? 'h1' : 'h2';
  return (
    <section className="nothing">
      <Title>{title}</Title>
      <p>{text}</p>
    </section>
  );
}

/** Follows the end of the log unless the person scrolled up. */
function Log({ text, label }: { text: string; label: string }) {
  const box = useRef<HTMLDivElement>(null);
  const follow = useRef(true);
  useLayoutEffect(() => {
    if (follow.current) box.current!.scrollTop = box.current!.scrollHeight;
  }, [text]);
  return (
    <div
      className="log job-log" role="log" aria-live="off" aria-labelledby={label} tabIndex={0} ref={box}
      onScroll={() => { const b = box.current!; follow.current = b.scrollTop + b.clientHeight >= b.scrollHeight - 4; }}
    >
      {text}
    </div>
  );
}

interface CardProps {
  job: Job;
  now: string;
  output: string;
  canRun: boolean;
  cancel: () => void;
  pull: () => void;
  again: () => void;
  /** Its command is already on screen, in the row above. */
  bare?: boolean;
}

export function JobCard({ job, now, output, canRun, cancel, pull, again, bare }: CardProps) {
  const id = useId();
  const { result, color, before } = outcome(job);
  const time = took(job, now);
  const held = job.state === 'paused' || job.state === 'waiting';
  return (
    <section className="jobcard">
      <div className={bare ? 'job-head bare' : 'job-head'}>
        <div>
          <h2 className={bare ? 'vh' : 'mono'} id={id}>{bare ? `Output of ${job.command}` : job.command}</h2>
          {!bare && (
            <div className="c-mute">
              <Project job={job} />, <span className={color}>{result}</span>{held ? job.why && `: ${job.why}` : time && ` ${before} ${time}`}
            </div>
          )}
        </div>
        {!bare && canCancel(job) && <button type="button" className="btn" onClick={cancel}>Cancel job</button>}
        {!bare && job.state === 'cancelling' && <button type="button" className="btn" disabled>Cancelling</button>}
        {!isLive(job) && (
          <>
            <button type="button" className="btn" onClick={pull}>Bring files back</button>
            <button type="button" className="btn" disabled={!canRun} onClick={again}>Run again</button>
          </>
        )}
      </div>
      {job.state !== 'waiting' && <Log key={job.name} label={id} text={output || (isLive(job) ? 'Waiting for output' : '')} />}
    </section>
  );
}

/** A card with the output of its job, read while the card is on screen. */
export function LiveCard({ mac, ...card }: Omit<CardProps, 'output'> & { mac: string }) {
  const output = useOutput(mac, card.job.state === 'waiting' ? undefined : card.job);
  return <JobCard {...card} output={output} />;
}

interface TableProps {
  mac: Mac;
  now: string;
  selected: string;
  pick: (job: string) => void;
}

export function JobTable({ mac, now, selected, pick }: TableProps) {
  return (
    <div className="jobs-table">
      <table>
        <thead>
          <tr>
            <th scope="col">Command</th>
            <th scope="col">Project</th>
            <th scope="col">Result</th>
            <th scope="col">Time</th>
          </tr>
        </thead>
        <tbody>
          {mac.jobs.map((job) => {
            const { result, color } = outcome(job);
            return (
              <tr key={job.name} className={job.name === selected ? 'on' : undefined}>
                <th scope="row">
                  <button type="button" className="pick" aria-pressed={job.name === selected} onClick={() => pick(job.name)}><Sign job={job.state} /><Mid text={job.command} mono /></button>
                </th>
                <td>{job.project}</td>
                <td className={color}>{result}</td>
                <td className="c-mute">{took(job, now)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
