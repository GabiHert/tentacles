// Several jobs on one Mac: what runs, what is paused and what waits its turn.
import type { Job, Mac } from '../api';

// Running first, then paused, then waiting.
const rank: Partial<Record<Job['state'], number>> = { running: 0, cancelling: 0, paused: 1, waiting: 2 };

export const isLive = (job: Job) => job.state in rank;
export const canCancel = (job: Job) => isLive(job) && job.state !== 'cancelling';

/** The jobs not over yet; those that wait, in the order they queued. */
export const liveJobs = (mac: Mac) =>
  mac.jobs.filter(isLive).sort((a, b) =>
    rank[a.state]! - rank[b.state]! || (a.state === 'waiting' ? (a.queued ?? '').localeCompare(b.queued ?? '') : 0));

/** An octopus has eight arms; the popover has room for five of them. */
export const ARMS = { popover: 5, window: 8 };

/** The jobs to draw: the live ones there is room for, else the newest job. */
export function drawn(mac: Mac, room: number): Job[] {
  const live = liveJobs(mac);
  return live.length ? live.slice(0, room) : mac.jobs.slice(0, 1);
}
