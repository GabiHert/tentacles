import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import type { Actions, Mac, State } from '../api';
import { Arms } from '../shared/Arms';
import { useCall } from '../shared/context';
import { codeOf, errorText } from '../shared/errors';
import { ARMS, canCancel, drawn, liveJobs } from '../shared/jobs';
import { Mid } from '../shared/Mid';
import { look, type Look } from '../shared/modes';
import { Octo } from '../shared/Octo';
import { Sign } from '../shared/Sign';
import { stoppedOn, useStart, type Start } from '../shared/useStart';

export interface PopoverInitial {
  /** The Mac that is open. */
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
  return look(m, state).live && drawn(m, ARMS.popover).some((j) => j.name === job && canCancel(j));
}

/** Follows the content, up to 640. */
const clamp = (h: number) => Math.min(640, Math.max(200, Math.ceil(h)));

export function Popover({ state, initial = {} }: { state: State; initial?: PopoverInitial }) {
  const call = useCall();
  const first = state.macs.find((m) => m.default) ?? state.macs[0];
  // Until the person picks one, the default Mac is open.
  const [picked, setOpen] = useState(initial.open);
  const open = state.macs.find((m) => m.alias === picked) ?? first;
  const [chosen, setChosen] = useState('');
  const [asked, setAsked] = useState<Question | undefined>(() => {
    const mac = state.macs.find((m) => m.alias === (initial.open ?? first?.alias));
    return initial.confirm && mac ? { kind: initial.confirm, mac: mac.alias, job: drawn(mac, ARMS.popover)[0]?.name } : undefined;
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

  if (!open) {
    return (
      <main className="popover pop-empty" ref={root}>
        <div className="pop-list" ref={list}>
          <div ref={inner}>
            <Octo size={48} />
            <h1>No Macs yet</h1>
            <p>Borrow a Mac and send it your heavy jobs. It works only while its lid is closed and its charger is connected.</p>
            <button type="button" className="btn pri" onClick={() => run('openWindow', { view: 'setup' })}>Add a Mac</button>
          </div>
        </div>
      </main>
    );
  }

  const l = look(open, state);
  const others = state.macs.filter((m) => m !== open);
  const { update } = state.app;
  const notice: { text: string; action?: string; go?: () => void } | undefined =
    error ? { text: error, action: 'Close', go: () => setError('') }
    : state.offline ? { text: 'Your Mac is off the network.' }
    : update.state === 'new' ? { text: `Version ${update.latest} is out.`, action: 'Update', go: () => run('installUpdate', {}) }
    : update.state === 'failed' && update.error === 'other' && update.latest ? { text: `The update did not finish. You still have ${state.app.version}.`, action: 'Try again', go: () => run('installUpdate', {}) }
    : update.state === 'downloading' ? { text: `Downloading version ${update.latest}. The app restarts by itself.` }
    : update.state === 'updated' && !dismissed ? { text: `Updated to version ${state.app.version}.`, action: 'Close', go: () => setDismissed(true) }
    : state.uselessCable ? { text: 'The cable between the Macs makes no network. Use a Thunderbolt cable.' }
    : undefined;

  return (
    <main className="popover" ref={root}>
      {notice && (
        <div className="pop-notice" role="status">
          <span>{notice.text}</span>
          {notice.action && <button type="button" className="btn" onClick={notice.go}>{notice.action}</button>}
        </div>
      )}
      <div className="pop-list" ref={list}>
        <div ref={inner}>
          <Details
            key={open.alias} mac={open} look={l} now={state.now} chosen={chosen} choose={(job) => setChosen(job === chosen ? '' : job)}
            confirm={asked?.mac === open.alias ? asked : undefined}
            setConfirm={(kind, job) => setAsked(kind ? { kind, mac: open.alias, job } : undefined)}
            run={run} starts={starts} retry={retrying.includes(open.alias) ? undefined : () => retry(open)}
          />
          {others.length > 0 && (
            <div className="pop-others">
              {others.map((mac) => {
                const o = look(mac, state);
                const live = o.kind === 'working' ? liveJobs(mac).length : 0;
                return (
                  <button type="button" key={mac.alias} title={o.why} onClick={() => { setOpen(mac.alias); setAsked(undefined); setChosen(''); }}>
                    <Sign mac={o.kind} />
                    <Mid text={mac.alias} />
                    <span className={o.kind === 'keychanged' ? 'c-bad' : o.warn ? 'c-warn' : 'c-mute'}>{live ? `${live} ${live === 1 ? 'job' : 'jobs'}` : o.label}</span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      </div>
      <footer className="pop-foot">
        <button type="button" className="txt" onClick={() => run('openWindow', { view: 'mac', mac: open.alias, tab: 'overview' })}>Open tentacles</button>
        {l.live && (
          l.kind === 'maintenance'
            ? <button type="button" className="txt" onClick={() => (open.lidClosed ? resume(open) : setAsked({ kind: 'resume', mac: open.alias }))}>End maintenance</button>
            : <button type="button" className="txt" onClick={() => run('pause', { mac: open.alias }, open)}>Pause for 1 hour</button>
        )}
        <button type="button" className="txt last" onClick={() => run('openWindow', { view: 'mac', tab: 'settings' })}>Settings</button>
      </footer>
    </main>
  );
}

interface DetailsProps {
  mac: Mac;
  look: Look;
  now: string;
  chosen: string;
  choose: (job: string) => void;
  confirm?: Question;
  setConfirm: (c: '' | 'cancel' | 'resume', job?: string) => void;
  run: <K extends keyof Actions>(action: K, input: Actions[K]['in'], mac?: Mac) => void;
  starts: Start;
  /** Missing while the last one is pending. */
  retry?: () => void;
}

function Details({ mac, look: l, now, chosen, choose, confirm, setConfirm, run, starts, retry }: DetailsProps) {
  const jobs = l.live ? drawn(mac, ARMS.popover) : [];
  const live = l.live ? liveJobs(mac) : [];
  // A waiting job has no process for the lid to stop.
  const busy = live.some((j) => j.state !== 'waiting');
  const show = (view: Actions['openWindow']['in']) => run('openWindow', view);

  const cancelled = confirm?.kind === 'cancel' ? jobs.find((j) => j.name === confirm.job && canCancel(j)) : undefined;
  const ask = (text: string, keep: string, label: string, yes: () => void): ReactNode => (
    <div className="pop-ask">
      <p>{text}</p>
      <button type="button" className="btn" onClick={() => setConfirm('')}>{keep}</button>
      <button type="button" className="btn pri" onClick={() => { setConfirm(''); yes(); }}>{label}</button>
    </div>
  );

  const act: { label: string; go?: () => void } | undefined =
    l.kind === 'noanswer' ? { label: 'Try again', go: retry }
    : l.kind === 'checking' ? { label: 'Checking' }
    : l.kind === 'noguard' ? { label: 'Repair', go: () => show({ view: 'mac', mac: mac.alias, tab: 'overview', dialog: 'repair' }) }
    : l.kind === 'outdated' ? { label: 'Update', go: () => show({ view: 'mac', mac: mac.alias, tab: 'overview' }) }
    : undefined;
  const stopped = l.runs ? stoppedOn(mac) : [];
  const broken = stopped.length === 1 ? `${stopped[0]!.title} is not running. Jobs that need it will fail.`
    : stopped.length ? `${stopped.length} extensions are not running. Jobs that need them will fail.` : '';
  // What the lid does is always there.
  const note = l.kind === 'working' ? `${l.why}. ${busy ? 'Opening the lid stops everything at once.' : 'Ready for a job.'}` : l.kind === 'lid' ? `Lid open. ${l.text}`
    : `${l.why}${l.why && '. '}${l.text}`;

  return (
    <section>
      <Arms
        name={mac.alias} on={l.runs} jobs={jobs} now={now} chosen={chosen} choose={choose}
        more={live.length ? live.length - jobs.length : 0}
        showMore={() => show({ view: 'mac', mac: mac.alias, tab: 'jobs' })}
        output={(job) => show({ view: 'mac', mac: mac.alias, tab: 'jobs', job: job.name })}
        cancel={(job) => setConfirm('cancel', job.name)}
        under={(job) => cancelled === job && ask(
          `Cancel this job? ${job.state === 'waiting' ? 'It has not started. It leaves the queue.' : 'Its output is kept.'}`,
          'Keep running', 'Cancel job', () => run('cancelJob', { mac: mac.alias, job: job.name }, mac),
        )}
      >
        <h1><Mid text={mac.alias} /></h1>
        {l.kind === 'working' && <span className="vh">{l.label}</span>}
        {l.kind !== 'working' && <span className={`pop-state ${l.kind === 'keychanged' ? 'c-bad' : l.warn ? 'c-warn' : 'c-mute'}`}><Sign mac={l.kind} />{l.label}</span>}
      </Arms>
      {broken && (
        <div className="pop-broken">
          <span className="c-warn">{broken}</span>
          <button type="button" className="btn" disabled={stopped.every((e) => starts.starting(mac, e))} onClick={() => starts.start(mac, stopped.map((e) => e.name))}>Start again</button>
        </div>
      )}
      <p className="pop-note">{note}</p>
      {confirm?.kind === 'resume' && ask(
        `Its lid is open. Ending maintenance closes the session of the user ${mac.user} there, with any unsaved work.`,
        'Not now', 'End it', () => run('resume', { mac: mac.alias, confirmed: true }, mac),
      )}
      {act && <button type="button" className="btn pop-act" disabled={!act.go} onClick={act.go}>{act.label}</button>}
    </section>
  );
}
