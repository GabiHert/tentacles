// A job's project, followed by its image when it runs in a container.
import type { Job } from '../api';

/** A long image name shows only its last part, and all of it as a title. */
export function Image({ name }: { name: string }) {
  const short = name.slice(name.lastIndexOf('/') + 1);
  return <span className="image" title={short === name ? undefined : name}>{short}</span>;
}

export function Project({ job }: { job: Job }) {
  return (
    <>
      {job.project}
      {job.image && <>, <Image name={job.image} /></>}
    </>
  );
}

/** The same as words, to go after the project. */
export const imageOf = (job: Job) => (job.image ? `, ${job.image.slice(job.image.lastIndexOf('/') + 1)}` : '');
