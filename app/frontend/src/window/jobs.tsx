import { useId, useLayoutEffect, useRef } from 'react';
import type { Job, Mac } from '../api';
import { duration, secondsBetween } from '../shared/format';

export const isRunning = (job: Job) => job.state === 'running' || job.state === 'cancelling';

/** How a job went, in the words of the card and the table. */
export function outcome(job: Job): { result: string; color: string; before: string } {
  switch (job.state) {
    case 'running': return { result: 'Running', color: 'c-coral', before: 'for' };
    case 'cancelling': return { result: 'Cancelling', color: 'c-mute', before: 'after' };
    case 'cancelled': return { result: 'Cancelled', color: 'c-mute', before: 'after' };
    case 'succeeded': return { result: 'Succeeded', color: 'c-ink', before: 'in' };
    case 'failed': return { result: `Failed, exit code ${job.exitCode}`, color: 'c-amber', before: 'after' };
    case 'interrupted': return {
      result: job.cause === 'lid' ? 'Stopped, lid opened' : job.cause === 'charger' ? 'Stopped, charger out' : 'Stopped',
      color: 'c-amber', before: 'after',
    };
  }
}

/** Empty when the job stopped and nothing says when. */
function took(job: Job, now: string): string {
  const end = job.ended ?? (isRunning(job) ? now : undefined);
  return end ? duration(secondsBetween(job.started, end)) : '';
}

export function Nothing({ title, text }: { title: string; text: string }) {
  return (
    <section className="card nothing">
      <h3>{title}</h3>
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
}

export function JobCard({ job, now, output, canRun, cancel, pull, again }: CardProps) {
  const id = useId();
  const { result, color, before } = outcome(job);
  const time = took(job, now);
  return (
    <section className="card jobcard">
      <div className="job-head">
        <div>
          <h3 className="mono" id={id}>{job.command}</h3>
          <div>
            {job.project}, <span className={color}>{result}</span>{time && ` ${before} ${time}`}
          </div>
        </div>
        {job.state === 'running' && <button type="button" className="btn" onClick={cancel}>Cancel job</button>}
        {job.state === 'cancelling' && <button type="button" className="btn" disabled>Cancelling</button>}
        {!isRunning(job) && (
          <>
            <button type="button" className="btn" onClick={pull}>Bring files back</button>
            <button type="button" className="btn" disabled={!canRun} onClick={again}>Run again</button>
          </>
        )}
      </div>
      <Log key={job.name} label={id} text={output || (isRunning(job) ? 'Waiting for output' : '')} />
    </section>
  );
}

interface TableProps {
  mac: Mac;
  now: string;
  selected: string;
  pick: (job: string) => void;
}

export function JobTable({ mac, now, selected, pick }: TableProps) {
  return (
    <div className="card jobs-table">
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
                  <button type="button" className="mono" aria-pressed={job.name === selected} onClick={() => pick(job.name)}>{job.command}</button>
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
