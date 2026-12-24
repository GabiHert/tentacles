// Several jobs on one Mac: what runs, what is paused and what waits its turn.
import type { Job, JobState, Mac } from '../api';

/** A job with the states and fields the queue adds. */
export type QueueJob = Omit<Job, 'state'> & {
  state: JobState | 'waiting' | 'paused';
  /** Why it is paused or waiting: one sentence without a full stop. */
  why?: string;
  queued?: string;
  ownFolder?: boolean;
};

export const jobsOf = (mac: Mac): QueueJob[] => mac.jobs as QueueJob[];

// Running first, then paused, then waiting.
const rank: Partial<Record<QueueJob['state'], number>> = { running: 0, cancelling: 0, paused: 1, waiting: 2 };

export const isLive = (job: QueueJob) => job.state in rank;
export const canCancel = (job: QueueJob) => isLive(job) && job.state !== 'cancelling';

/** The jobs not over yet; those that wait, in the order they queued. */
export const liveJobs = (mac: Mac) =>
  jobsOf(mac).filter(isLive).sort((a, b) =>
    rank[a.state]! - rank[b.state]! || (a.state === 'waiting' ? (a.queued ?? '').localeCompare(b.queued ?? '') : 0));

/** What the popover lists: three live jobs at most, else the newest job. */
export function popoverJobs(mac: Mac): QueueJob[] {
  const live = liveJobs(mac);
  return live.length ? live.slice(0, 3) : jobsOf(mac).slice(0, 1);
}
