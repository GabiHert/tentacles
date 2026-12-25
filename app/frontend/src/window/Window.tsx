import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { Job, State, Tab } from '../api';
import { Setup, type SetupInitial } from '../setup/Setup';
import { useCall } from '../shared/context';
import { codeOf, errorText } from '../shared/errors';
import { liveJobs } from '../shared/jobs';
import { look, tone } from '../shared/modes';
import { Octo } from '../shared/Octo';
import { stoppedOn, useStart } from '../shared/useStart';
import { ClaudePage, linked, type ClaudeActions } from './claude';
import { DialogView, isOver, useDialog, type DialogState } from './dialogs';
import { Extensions } from './extensions';
import { JobTable, LiveCard, Nothing, WaitingLines } from './jobs';
import { Numbers } from './overview';
import { Settings } from './settings';

export interface WindowInitial {
  view?: State['show']['view'];
  mac?: string;
  tab?: Tab;
  job?: string;
  dialog?: DialogState;
  toast?: string;
  setup?: SetupInitial;
}

const tabs: [Tab, string][] = [['overview', 'Overview'], ['jobs', 'Jobs'], ['extensions', 'Extensions'], ['settings', 'Settings']];

export function Window({ state, initial = {} }: { state: State; initial?: WindowInitial }) {
  const call = useCall();
  const [view, setView] = useState(initial.view ?? 'mac');
  const [alias, setAlias] = useState(initial.mac ?? '');
  const [tab, setTab] = useState<Tab>(initial.tab ?? 'overview');
  const [picked, setPicked] = useState(initial.job ?? '');
  const [toast, setToast] = useState(initial.toast ?? '');
  // The view the person left for the setup, to go back to.
  const [from, setFrom] = useState<'mac' | 'claude'>();

  const mac = state.macs.find((m) => m.alias === alias) ?? state.macs.find((m) => m.default) ?? state.macs[0];
  const userOf = useCallback((name: string) => ({ mac: name, user: state.macs.find((m) => m.alias === name)?.user }), [state.macs]);
  const dialogs = useDialog(initial.dialog, setToast, userOf);
  const { dialog, ask, run } = dialogs;
  const starts = useStart(state.macs, (e, m) => setToast(errorText(e, { mac: m.alias, user: m.user })));

  const l = mac && look(mac, state);
  const jobs = mac ? mac.jobs : [];
  const live = mac ? liveJobs(mac) : [];
  const waiting = live.filter((j) => j.state === 'waiting');
  const active = live.filter((j) => j.state !== 'waiting');
  // The Jobs tab draws the chosen job; the Overview, each one under way, or
  // else the newest one that had its turn.
  const chosen = jobs.find((j) => j.name === picked) ?? jobs[0];
  const cards = tab === 'jobs' ? (chosen ? [chosen] : [])
    : active.length ? active : jobs.filter((j) => j.state !== 'waiting').slice(0, 1);
  const lines = tab === 'overview' ? waiting : [];
  // A running job no longer refuses one: it waits its turn.
  const canRun = !!l?.runs;
  const dialogMac = state.macs.find((m) => m.alias === dialog?.mac);
  const dialogJob = dialogMac?.jobs.find((j) => j.name === dialog?.job);

  const password = (target: string, name = mac!.alias) => ask({ kind: 'password', mac: name, target, values: { pw: '' } });
  const again = (name: string, job?: Job) => {
    // Only what the job had, so a plain one is asked for as before.
    const like = job && Object.fromEntries((['image', 'keep', 'memoryGB'] as const).filter((k) => job[k]).map((k) => [k, job[k]]));
    ask({ kind: 'newjob', mac: name, like, values: { folder: job?.folder ?? '', cmd: job?.command ?? '' } });
  };

  useLayoutEffect(() => {
    if (dialog && isOver(dialog, dialogMac, state.now)) dialogs.shut();
  });

  // A click in the popover or on a notification says where to go.
  const followed = useRef(0);
  // The Macs a "Try again" has not answered for yet.
  const [retrying, setRetrying] = useState<string[]>([]);
  useLayoutEffect(() => {
    const { show } = state;
    if (show.id === followed.current) return;
    followed.current = show.id;
    setView(show.view);
    setFrom(undefined);
    setToast('');
    dialogs.shut();
    if (show.mac) setAlias(show.mac);
    if (show.tab) setTab(show.tab);
    if (show.job) setPicked(show.job);
    const target = state.macs.find((m) => m.alias === show.mac) ?? mac;
    if (show.dialog === 'repair' && target) password('repair', target.alias);
    if (show.dialog === 'newjob' && target) again(target.alias, target.jobs.find((j) => j.name === show.job));
  }, [state.show.id]);

  // The password was accepted once the work it was for is under way.
  useEffect(() => {
    if (dialog?.kind !== 'password' || !dialog.pending || !dialogMac) return;
    const started = dialog.target === 'update' || dialog.target === 'repair'
      ? dialogMac.versionState === 'updating'
      : dialogMac.extensions.find((e) => e.name === dialog.target)?.state === 'installing';
    if (started) dialogs.shut();
  });

  const go = (name: string) => () => { setAlias(name); setView('mac'); setToast(''); };
  const direct = <T extends Parameters<typeof run>[0]>(send: T) => run(send, mac?.alias);

  if (view === 'setup') {
    return (
      <div className="setup-view">
        <Setup
          state={state}
          initial={initial.setup}
          onLeave={from || state.macs.length ? () => setView(from ?? 'mac') : undefined}
          onDone={(next, name) => { setAlias(name); setTab('overview'); setView(next); }}
        />
      </div>
    );
  }

  const claude: ClaudeActions = {
    connect: () => ask({ kind: 'connect' }),
    disconnect: () => ask({ kind: 'disconnect' }),
    repair: () => direct({ action: 'connectDesktop', input: {} }),
    restart: () => call('restartDesktop', {}).then(
      () => setToast('Claude Desktop can use your Macs'),
      (e) => setToast(errorText(e)),
    ),
    test: () => call('testDesktop', {}).then(
      ({ macs }) => setToast(`The MCP server answered with ${macs} ${macs === 1 ? 'Mac' : 'Macs'}`),
      (e) => setToast(errorText(e)),
    ),
    showFile: () => direct({ action: 'showDesktopConfig', input: {} }),
    connectCode: () => direct({ action: 'connectCode', input: {}, done: () => setToast('Skill installed. New Claude Code sessions will use it.') }),
    disconnectCode: () => direct({ action: 'disconnectCode', input: {} }),
    lookAgain: () => direct({ action: 'lookForClaude', input: {} }),
    other: () => ask({ kind: 'other' }),
    signIn: (name) => ask({ kind: 'token', mac: name, values: { token: '' } }),
    install: (name) => { setAlias(name); setTab('extensions'); setView('mac'); },
  };
  const edge = l?.warn ? 'banner warn' : 'banner';
  const stopped = l?.runs && mac ? stoppedOn(mac) : [];
  // Sent without a yes while the lid looks closed: if it is open after all, ask.
  const resume = (name: string) => void call('resume', { mac: name }).catch((e) => {
    if (codeOf(e) === 'lidopen') ask({ kind: 'resume', mac: name, told: true });
    else setToast(errorText(e, userOf(name)));
  });
  const act = () => {
    if (l!.kind === 'noguard') password('repair');
    else if (l!.kind === 'outdated') password('update');
    else {
      const name = mac!.alias;
      setRetrying((all) => [...all, name]);
      call('refresh', { mac: name })
        .catch((e) => setToast(errorText(e, userOf(name))))
        .finally(() => setRetrying((all) => all.filter((a) => a !== name)));
    }
  };

  return (
    <div className="window">
      <nav aria-label="Macs">
        <div className="brand">
          <Octo size={34} />
          <span>tentacles</span>
        </div>
        {state.macs.map((m) => {
          const kind = look(m, state);
          return (
            <button type="button" className={`side-item side-mac ${tone(kind.kind)}`} key={m.alias} aria-current={view === 'mac' && m === mac} onClick={go(m.alias)}>
              <span className="dot" />
              <span>
                <span>{m.alias}</span>
                <span>{kind.label}</span>
              </span>
            </button>
          );
        })}
        <button type="button" className="btn add" onClick={() => { setFrom(view === 'claude' ? 'claude' : 'mac'); setView('setup'); setToast(''); }}>Add a Mac</button>
        <button type="button" className="side-item side-claude" aria-current={view === 'claude'} onClick={() => { setView('claude'); setToast(''); }}>
          <span>Claude and MCP</span>
          <span>{linked(state)}</span>
        </button>
      </nav>
      <main>
        {view === 'claude' && <ClaudePage state={state} actions={claude} />}
        {view === 'mac' && !mac && (
          <div className="no-macs">
            <Nothing page title="No Macs yet" text="Borrow a Mac and send it your heavy jobs. It works only while its lid is closed and its charger is connected." />
          </div>
        )}
        {view === 'mac' && mac && l && (
          <>
            <header>
              <h1>{mac.alias}</h1>
              <span className={`pill ${tone(l.kind)}`}>{l.label}</span>
              <span className="address">{mac.user}@{mac.address}</span>
              {l.live && (
                <button type="button" className="btn" onClick={() => {
                  if (l.kind !== 'maintenance') direct({ action: 'pause', input: { mac: mac.alias } });
                  else if (mac.lidClosed) resume(mac.alias);
                  else ask({ kind: 'resume', mac: mac.alias });
                }}>
                  {l.kind === 'maintenance' ? 'End maintenance' : 'Pause for 1 hour'}
                </button>
              )}
              <button type="button" className="btn pri" disabled={!canRun} onClick={() => again(mac.alias)}>New job</button>
            </header>
            <div className="tabs">
              {tabs.map(([key, name]) => (
                <button type="button" key={key} aria-pressed={tab === key} onClick={() => { setTab(key); setToast(''); }}>{name}</button>
              ))}
            </div>
            {l.title && (
              <div className={edge} role="status">
                <div>
                  <div>{l.title}</div>
                  <div>{l.text}</div>
                </div>
                {l.action && <button type="button" className="btn" disabled={l.kind === 'noanswer' && retrying.includes(mac.alias)} onClick={act}>{l.action}</button>}
              </div>
            )}
            {tab === 'overview' && stopped.length > 0 && (
              <div className="banner warn" role="status">
                <div>
                  <div>{stopped.length === 1 ? `${stopped[0]!.title} is not running on ${mac.alias}` : `${stopped.length} extensions are not running on ${mac.alias}`}</div>
                  <div>The guard stopped it with everything else. Jobs that need it will fail.</div>
                </div>
                <button type="button" className="btn" disabled={stopped.every((e) => starts.starting(mac, e))} onClick={() => starts.start(mac, stopped.map((e) => e.name))}>
                  Start again
                </button>
              </div>
            )}
            <div className="panel">
              {tab === 'overview' && <Numbers mac={mac} live={l.live} />}
              {tab === 'jobs' && !l.live && <Nothing title="Jobs are on that Mac" text={`They show up here when ${mac.alias} answers.`} />}
              {tab === 'jobs' && l.live && chosen && <JobTable mac={mac} now={state.now} selected={chosen.name} pick={setPicked} />}
              {(tab === 'overview' || tab === 'jobs') && l.live && (
                <>
                  {cards.map((job) => (
                    <LiveCard
                      key={job.name}
                      mac={mac.alias}
                      job={job}
                      now={state.now}
                      canRun={canRun}
                      cancelName={cards.length > 1 || lines.length ? `Cancel job, ${job.command}` : undefined}
                      cancel={() => ask({ kind: 'cancel', mac: mac.alias, job: job.name })}
                      pull={() => ask({ kind: 'pull', mac: mac.alias, job: job.name, values: { path: 'dist' } })}
                      again={() => again(mac.alias, job)}
                    />
                  ))}
                  {lines.length > 0 && <WaitingLines jobs={lines} cancel={(job) => ask({ kind: 'cancel', mac: mac.alias, job })} />}
                  {!cards.length && !lines.length && (
                    <Nothing title="No jobs yet" text={l.runs ? `Start one here, or ask Claude to run something on ${mac.alias}.` : 'You can send jobs when this Mac is working.'} />
                  )}
                </>
              )}
              {tab === 'jobs' && l.live && mac.jobs.length > 0 && (
                <div className="clean">
                  <span>Finished jobs keep their output until you clean them.</span>
                  <button type="button" className="btn" onClick={() => ask({ kind: 'clean', mac: mac.alias })}>Clean finished jobs</button>
                </div>
              )}
              {tab === 'extensions' && (
                <Extensions mac={mac} now={state.now} toast={setToast} starts={starts} install={password} create={() => ask({ kind: 'create', mac: mac.alias })} />
              )}
              {tab === 'settings' && (
                <Settings
                  state={state}
                  mac={mac}
                  checkApp={() => direct({ action: 'checkUpdate', input: {} })}
                  installApp={() => direct({ action: 'installUpdate', input: {} })}
                  updateMac={() => password('update')}
                  set={(s) => direct({ action: 'setSettings', input: s })}
                  openNotifications={() => direct({ action: 'openNotificationSettings', input: {} })}
                  remove={() => ask({ kind: 'remove', mac: mac.alias })}
                />
              )}
            </div>
          </>
        )}
      </main>
      {toast && (
        <div className="toast" role="status">
          {toast}
          <button type="button" onClick={() => setToast('')}>Close</button>
        </div>
      )}
      <DialogView dialogs={dialogs} state={state} mac={dialogMac} job={dialogJob} toast={setToast} started={setPicked} />
    </div>
  );
}
