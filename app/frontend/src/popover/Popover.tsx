import { Fragment, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import type { Actions, Job, Mac, State } from '../api';
import { useCall } from '../shared/context';
import { codeOf, errorText } from '../shared/errors';
import { duration, percent, secondsBetween, size } from '../shared/format';
import { canCancel, liveJobs, popoverJobs } from '../shared/jobs';
import { dotted, look, tone, type Look } from '../shared/modes';
import { Octo } from '../shared/Octo';
import { Project } from '../shared/Project';
import { stoppedOn, useStart, type Start } from '../shared/useStart';

export interface PopoverInitial {
  /** The Mac whose card is open; '' for none. */
  open?: string;
  confirm?: 'cancel' | 'resume';
}

/** A question, and the Mac and job it was asked about. */
interface Question {
  kind: 'cancel' | 'resume';
  mac: string;
  job?: string;
  /** The service said the lid is open, which the screen did not know. */
  told?: boolean;
}

/** Whether what the question was about is still there. */
function stands({ kind, mac, job, told }: Question, state: State): boolean {
  const m = state.macs.find((x) => x.alias === mac);
  if (!m) return false;
  if (kind === 'resume') return m.mode === 'maintenance' && (!!told || !m.lidClosed);
  return look(m, state).live && popoverJobs(m).some((j) => j.name === job && canCancel(j));
}

/** 420 to 640, following the content. */
const clamp = (h: number) => Math.min(640, Math.max(420, Math.ceil(h)));

export function Popover({ state, initial = {} }: { state: State; initial?: PopoverInitial }) {
  const call = useCall();
  const first = state.macs.find((m) => m.default) ?? state.macs[0];
  // Until the person picks one, the default Mac is open.
  const [chosen, setOpen] = useState(initial.open);
  const open = chosen ?? first?.alias;
  const [asked, setAsked] = useState<Question | undefined>(() => {
    const mac = state.macs.find((m) => m.alias === (initial.open ?? first?.alias));
    return initial.confirm && mac ? { kind: initial.confirm, mac: mac.alias, job: popoverJobs(mac)[0]?.name } : undefined;
  });
  // Dropped for good, so it cannot come back about something else.
  if (asked && !stands(asked, state)) setAsked(undefined);
  const [error, setError] = useState('');
  const [dismissed, setDismissed] = useState(false);
  const root = useRef<HTMLElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const inner = useRef<HTMLDivElement>(null);
  const height = useRef(0);

  const run = <K extends keyof Actions>(action: K, input: Actions[K]['in'], mac?: Mac) => {
    setError('');
    call(action, input).catch((e) => setError(errorText(e, { mac: mac?.alias, user: mac?.user })));
  };

  const starts = useStart(state.macs, (e, mac) => setError(errorText(e, { mac: mac.alias, user: mac.user })));

  // The Macs a "Try again" has not answered for yet.
  const [retrying, setRetrying] = useState<string[]>([]);
  const retry = (mac: Mac) => {
    setError('');
    setRetrying((all) => [...all, mac.alias]);
    call('refresh', { mac: mac.alias })
      .catch((e) => setError(errorText(e, { mac: mac.alias, user: mac.user })))
      .finally(() => setRetrying((all) => all.filter((a) => a !== mac.alias)));
  };

  // Sent without a yes while the lid looks closed: if it is open after all, ask.
  const resume = (mac: Mac) => {
    setError('');
    call('resume', { mac: mac.alias }).catch((e) => {
      if (codeOf(e) !== 'lidopen') return setError(errorText(e, { mac: mac.alias, user: mac.user }));
      setOpen(mac.alias);
      setAsked({ kind: 'resume', mac: mac.alias, told: true });
    });
  };

  useLayoutEffect(() => {
    const natural = inner.current && list.current ? root.current!.offsetHeight - list.current.clientHeight + inner.current.offsetHeight : 0;
    const next = clamp(natural);
    if (next !== height.current) {
      height.current = next;
      // Not through run(), which would clear the error this height makes room for.
      call('popoverHeight', { height: next }).catch(() => {});
    }
  });

  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === 'Escape' && void call('closePopover', {}).catch(() => {});
    document.addEventListener('keydown', key);
    return () => document.removeEventListener('keydown', key);
  }, [call]);

  if (!state.macs.length) {
    return (
      <main className="pop-empty" ref={root}>
        <Octo size={128} />
        <h1>No Macs yet</h1>
        <p>Borrow a Mac and send it your heavy jobs. It works only while its lid is closed and its charger is connected.</p>
        <button type="button" className="btn pri" onClick={() => run('openWindow', { view: 'setup' })}>Add a Mac</button>
      </main>
    );
  }

  const all = (kind: string) => state.macs.every((m) => m.mode === kind);
  const working = state.macs.filter((m) => m.mode === 'working').length;
  const summary = all('checking') ? 'Looking for your Macs' : all('noanswer') ? 'No Mac answers' : `${working} of ${state.macs.length} Macs working`;
  const { update } = state.app;
  const notice: { text: string; action?: string; go?: () => void } | undefined =
    error ? { text: error, action: 'Close', go: () => setError('') }
    : state.offline ? { text: 'Your Mac is off the network.' }
    : update.state === 'new' ? { text: `Version ${update.latest} is out.`, action: 'Update', go: () => run('installUpdate', {}) }
    : update.state === 'failed' && update.error === 'other' && update.latest ? { text: `The update did not finish. You still have ${state.app.version}.`, action: 'Try again', go: () => run('installUpdate', {}) }
    : update.state === 'downloading' ? { text: `Downloading version ${update.latest}. The app restarts by itself.` }
    : update.state === 'updated' && !dismissed ? { text: `Updated to version ${state.app.version}.`, action: 'Close', go: () => setDismissed(true) }
    : undefined;

  return (
    <main className="popover" ref={root}>
      <header className="pop-head">
        <Octo size={44} />
        <div className="grow">
          <h1>tentacles</h1>
          <div className="pop-summary">{summary}</div>
        </div>
        <button type="button" className="btn pop-gear" aria-label="Settings" onClick={() => run('openWindow', { view: 'mac', tab: 'settings' })}>
          <svg aria-hidden="true" width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round">
            <path d="M4 7h9M19 7h1M4 17h1M11 17h9" />
            <circle cx="16" cy="7" r="3" />
            <circle cx="8" cy="17" r="3" />
          </svg>
        </button>
      </header>
      {notice && (
        <div className="pop-notice" role="status">
          <span className="grow">{notice.text}</span>
          {notice.action && <button type="button" className="btn" onClick={notice.go}>{notice.action}</button>}
        </div>
      )}
      <div className="pop-list" ref={list}>
        <div ref={inner}>
          {state.macs.map((mac, i) => {
            const l = look(mac, state);
            const isOpen = open === mac.alias;
            return (
              <div className={`pop-row ${tone(l.kind)}`} key={mac.alias}>
                <div className="pop-rail">
                  <svg aria-hidden="true" width="44" height="60" viewBox="0 0 44 60">
                    <path d="M22 0C22 24 24 32 38 32" strokeDasharray={dotted(l.kind) ? '1 11' : 'none'} />
                  </svg>
                  <div className={i === state.macs.length - 1 ? 'pop-stem last' : 'pop-stem'} />
                </div>
                <div className={isOpen ? 'pop-card open' : 'pop-card'}>
                  <button type="button" className="pop-pick" aria-expanded={isOpen} onClick={() => { setOpen(isOpen ? '' : mac.alias); setAsked(undefined); }}>
                    <span className="pop-name">
                      <span>{mac.alias}</span>
                      <span>{l.why}</span>
                    </span>
                    <span className="pill">{l.label}</span>
                  </button>
                  {isOpen && <Details mac={mac} look={l} now={state.now} confirm={asked?.mac === mac.alias ? asked : undefined} setConfirm={(kind, job) => setAsked(kind ? { kind, mac: mac.alias, job } : undefined)} run={run} resume={resume} starts={starts} retry={retrying.includes(mac.alias) ? undefined : () => retry(mac)} />}
                </div>
              </div>
            );
          })}
        </div>
      </div>
      <footer className="pop-foot">
        <button type="button" className="btn pri" onClick={() => run('openWindow', { view: 'setup' })}>Add a Mac</button>
        <button type="button" className="btn" onClick={() => run('openWindow', { view: 'mac' })}>Open tentacles</button>
      </footer>
    </main>
  );
}

/** The words of a job's line; `after` follows its project. */
function jobLine(job: Job, now: string): { text: string; color: string; after?: boolean } {
  const going = job.state === 'running' || job.state === 'cancelling';
  const end = job.ended ?? (going ? now : undefined);
  const time = end && job.started ? duration(secondsBetween(job.started, end)) : '';
  const why = job.why ? `: ${job.why}` : '';
  const took = (word: string) => (time ? ` ${word} ${time}` : '');
  switch (job.state) {
    case 'running': return { after: true, text: `, running for ${time}`, color: 'c-mute' };
    case 'cancelling': return { text: 'Cancelling', color: 'c-mute' };
    case 'paused': return { after: true, text: `, paused${why}`, color: 'c-amber' };
    case 'waiting': return { after: true, text: `, waiting${why}`, color: 'c-mute' };
    case 'cancelled': return { after: true, text: `, cancelled${took('after')}`, color: 'c-mute' };
    case 'succeeded': return { after: true, text: `, succeeded${took('in')}`, color: 'c-ink' };
    case 'failed': return { after: true, text: `, failed with exit code ${job.exitCode}`, color: 'c-amber' };
    case 'interrupted': return {
      text: job.cause === 'lid' ? (time ? `Stopped after ${time}, when the lid opened` : 'Stopped, lid opened')
        : job.cause === 'charger' ? 'Stopped, charger out' : 'Stopped',
      color: 'c-amber',
    };
  }
}

interface DetailsProps {
  mac: Mac;
  look: Look;
  now: string;
  confirm?: Question;
  setConfirm: (c: '' | 'cancel' | 'resume', job?: string) => void;
  run: <K extends keyof Actions>(action: K, input: Actions[K]['in'], mac?: Mac) => void;
  resume: (mac: Mac) => void;
  starts: Start;
  /** Missing while the last one is pending. */
  retry?: () => void;
}

function Details({ mac, look: l, now, confirm, setConfirm, run, resume, starts, retry }: DetailsProps) {
  const jobs = l.live ? popoverJobs(mac) : [];
  const live = l.live ? liveJobs(mac) : [];
  // A waiting job has no process for the lid to stop.
  const busy = live.some((j) => j.state !== 'waiting');
  const more = live.length - jobs.length;
  // With several rows, each button says which job it is for.
  const named = (word: string, job: Job) => (jobs.length > 1 ? `${word}, ${job.command}` : undefined);
  const stats = l.live ? mac.stats : undefined;
  const show = (view: Actions['openWindow']['in']) => run('openWindow', view);

  const cancelled = confirm?.kind === 'cancel' ? jobs.find((j) => j.name === confirm.job && canCancel(j)) : undefined;
  const asked =
    cancelled
      ? { text: `Cancel this job? ${cancelled.state === 'waiting' ? 'It has not started. It leaves the queue.' : 'Its output is kept.'}`, keep: 'Keep running', label: 'Cancel job', yes: () => run('cancelJob', { mac: mac.alias, job: cancelled.name }, mac) }
      : confirm?.kind === 'resume'
        ? { text: `Its lid is open. Ending maintenance closes the session of the user ${mac.user} there, with any unsaved work.`, keep: 'Not now', label: 'End it', yes: () => run('resume', { mac: mac.alias, confirmed: true }, mac) }
        : undefined;
  const box: ReactNode = asked && (
    <div className="pop-confirm">
      <span>{asked.text}</span>
      <div>
        <button type="button" className="btn" onClick={() => setConfirm('')}>{asked.keep}</button>
        <button type="button" className="btn pri" onClick={() => { setConfirm(''); asked.yes(); }}>{asked.label}</button>
      </div>
    </div>
  );

  const act: { label: string; go?: () => void } | undefined =
    l.kind === 'maintenance' ? { label: 'End maintenance', go: () => (mac.lidClosed ? resume(mac) : setConfirm('resume')) }
    : l.live ? { label: 'Pause for 1 hour', go: () => run('pause', { mac: mac.alias }, mac) }
    : l.kind === 'noanswer' ? { label: 'Try again', go: retry }
    : l.kind === 'checking' ? { label: 'Checking' }
    : l.kind === 'noguard' ? { label: 'Repair', go: () => show({ view: 'mac', mac: mac.alias, tab: 'overview', dialog: 'repair' }) }
    : l.kind === 'outdated' ? { label: 'Update', go: () => show({ view: 'mac', mac: mac.alias, tab: 'overview' }) }
    : undefined;
  // Software the guard stopped matters more than the usual line.
  const stopped = l.runs ? stoppedOn(mac) : [];
  const broken = stopped.length === 1 ? `${stopped[0]!.title} is not running. Jobs that need it will fail.`
    : stopped.length ? `${stopped.length} extensions are not running. Jobs that need them will fail.` : '';
  const note = confirm && asked ? '' : broken ? broken : l.kind === 'working' ? (busy ? 'Opening the lid stops everything at once.' : 'Ready for a job.') : l.text;

  return (
    <div className="pop-body">
      {stats && (
        <div className="pop-stats">
          {[
            ['CPU', `${Math.round(stats.cpuPercent)}%`, Math.round(stats.cpuPercent)],
            ['Memory', size(stats.memoryUsed), percent(stats.memoryUsed, stats.memoryTotal)],
            ['Disk', size(stats.diskUsed), percent(stats.diskUsed, stats.diskLimit || stats.diskTotal)],
          ].map(([label, value, pct]) => (
            <div key={label}>
              <span>{label}</span>
              <span>{value}</span>
              <span className="bar">
                <span style={{ width: `${pct}%` }} />
              </span>
            </div>
          ))}
        </div>
      )}
      {jobs.map((job) => (
        <Fragment key={job.name}>
          <div className="pop-job">
            <div className="grow">
              <div className="pop-cmd mono">{job.command}</div>
              <div className={`pop-result ${jobLine(job, now).color}`}>{jobLine(job, now).after && <Project job={job} />}{jobLine(job, now).text}</div>
            </div>
            {canCancel(job) && <button type="button" className="pop-link cancel" aria-label={named('Cancel', job)} onClick={() => setConfirm('cancel', job.name)}>Cancel</button>}
            <button type="button" className="pop-link" aria-label={named('Output', job)} onClick={() => show({ view: 'mac', mac: mac.alias, tab: 'jobs', job: job.name })}>Output</button>
          </div>
          {cancelled?.name === job.name && box}
        </Fragment>
      ))}
      {more > 0 && <button type="button" className="pop-link pop-more" onClick={() => show({ view: 'mac', mac: mac.alias, tab: 'jobs' })}>and {more} more</button>}
      {!cancelled && box}
      {note && !broken && <div className="pop-note">{note}</div>}
      {note && broken && (
        <div className="pop-note pop-broken">
          <span className="grow">{note}</span>
          <button type="button" className="pop-link" disabled={stopped.every((e) => starts.starting(mac, e))} onClick={() => starts.start(mac, stopped.map((e) => e.name))}>
            Start again
          </button>
        </div>
      )}
      {!asked && (
        <div className="pop-buttons">
          {act && <button type="button" className="btn act" disabled={!act.go} onClick={act.go}>{act.label}</button>}
          <button type="button" className="btn" onClick={() => show({ view: 'mac', mac: mac.alias, tab: 'overview' })}>Details</button>
        </div>
      )}
    </div>
  );
}
