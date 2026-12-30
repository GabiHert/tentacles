// One scene for each board of the design, except those macOS draws itself.
import type { ReactElement } from 'react';
import type { ErrorCode, Job, Setup as SetupState, State } from '../api';
import { Popover, type PopoverInitial } from '../popover/Popover';
import { Setup, type SetupInitial } from '../setup/Setup';
import { CallContext, type Call } from '../shared/context';
import type { DialogState } from '../window/dialogs';
import { Window, type WindowInitial } from '../window/Window';
import { Controls } from './controls';
import { at, bedroom, extensions, job, jobs, mac, office, outputs, queued, setup, state, stats, studio } from './data';

export interface Scene {
  name: string;
  width: number;
  height: number;
  render: () => ReactElement;
}

/** Answers the output of a job and nothing else, so what is under way stays so. */
function calls(s: State): Call {
  return ((action: string, input: { job?: string }) => {
    if (action !== 'output') return new Promise(() => {});
    const done = s.macs.some((m) => m.jobs.some((j) => j.name === input.job && j.state === 'succeeded'));
    const text = outputs[input.job!] ?? '';
    return Promise.resolve({ text: done ? text.replace('RUNS', 'PASS') : text });
  }) as Call;
}

const scene = (name: string, width: number, height: number, s: State, view: ReactElement): Scene => ({
  name, width, height, render: () => <CallContext.Provider value={calls(s)}>{view}</CallContext.Provider>,
});

// The popover.

const test = (s: Job['state'] = 'running', minutes = 12, cause?: Job['cause']) => [job('a1', 'npm ci && npm test', 'my-project', s, minutes, { cause })];
const popOffice = (more: Parameters<typeof office>[0] = {}) => office({ jobs: test(), ...more });
const idle = (more: Parameters<typeof office>[0] = {}) => popOffice({ jobs: [], stats: stats(false), ...more });
const calmStudio = studio({ stats: undefined });
const popState = (first = popOffice(), more: Partial<State> = {}) => state({ macs: [first, calmStudio, bedroom()], ...more });
const pop = (name: string, s: State, initial?: PopoverInitial, height = 640) => scene(name, 400, height, s, <Popover state={s} initial={initial} />);
const update = (s: State['app']['update']) => ({ app: { ...state().app, update: s } });
const gone = (alias: 'office' | 'studio' | 'bedroom') => ({ ...bedroom(), alias, default: alias === 'office' });

const popovers: Scene[] = [
  pop('Main', popState()),
  pop('Empty', state({ macs: [] }), undefined, 420),
  pop('PopIdle', popState(idle())),
  pop('PopDone', popState(popOffice({ jobs: test('succeeded', 14), stats: stats(false) }))),
  pop('PopFailed', popState(popOffice({ jobs: test('failed', 14), stats: stats(false) }))),
  pop('PopCancel', popState(), { confirm: 'cancel' }),
  pop('PopCancelling', popState(popOffice({ jobs: test('cancelling') }))),
  pop('PopMaintenance', popState(popOffice({ mode: 'maintenance', maintenanceUntil: at(14, 18) }))),
  pop('PopResume', state({ macs: [idle(), studio({ stats: undefined, mode: 'maintenance', maintenanceUntil: at(14, 18) }), bedroom()] }), { open: 'studio', confirm: 'resume' }),
  pop('PopInterrupted', popState(popOffice({ mode: 'stopped', lidClosed: false, jobs: test('interrupted', 12, 'lid'), stats: stats(false) }))),
  pop('PopCharger', popState(idle({ mode: 'stopped', onCharger: false }))),
  pop('PopNoAnswer', popState(idle()), { open: 'bedroom' }),
  pop('PopChecking', state({ macs: [idle({ mode: 'checking' }), studio({ mode: 'checking', stats: undefined }), bedroom({ mode: 'checking' })] })),
  pop('PopNoGuard', popState(idle({ mode: 'unprotected' }))),
  pop('PopOffline', state({ offline: true, macs: [gone('office'), gone('studio'), gone('bedroom')] })),
  pop('PopUpdate', popState(idle(), update({ state: 'new', latest: '0.5.1' }))),
  pop('PopUpdating', popState(idle(), update({ state: 'downloading', latest: '0.5.1' }))),
];

// The window.

const working = office();
const done = office({ jobs: jobs('succeeded'), stats: stats(false) });
const empty = office({ jobs: [], stats: stats(false) });
const lid = office({ mode: 'stopped', lidClosed: false, jobs: jobs('interrupted', 'lid'), stats: stats(false) });
const winState = (first = working, more: Partial<State> = {}) => state({ macs: [first, studio(), bedroom()], ...more });
const claudeState = (more: Partial<State['claude']>) => winState(working, { claude: { ...state().claude, ...more } });

const dialog = (kind: DialogState['kind'], more: Partial<DialogState> = {}): DialogState => ({ id: 1, kind, mac: 'office', values: {}, ...more });
const newJob = (cmd: string, more: Partial<DialogState> = {}) => dialog('newjob', { values: { folder: '~/code/my-project', cmd }, ...more });
const pull = (more: Partial<DialogState> = {}) => dialog('pull', { job: 'a1', values: { path: 'dist' }, ...more });
const password = (more: Partial<DialogState> = {}) => dialog('password', { target: 'disk-limit', values: { pw: '' }, ...more });
const create = (name: string, more: Partial<DialogState> = {}) => dialog('create', { values: { name }, ...more });
const token = (more: Partial<DialogState> = {}) => dialog('token', { mac: 'studio', values: { token: '' }, ...more });

const win = (name: string, s: State, initial?: WindowInitial) => scene(name, 1180, 840, s, <Window state={s} initial={initial} />);
const overview = (name: string, first = working, initial?: WindowInitial) => win(name, winState(first), initial);
const jobsTab = (name: string, first = working, initial: WindowInitial = {}) => win(name, winState(first), { tab: 'jobs', ...initial });
const extTab = (name: string, first = working, initial: WindowInitial = {}) => win(name, winState(first), { tab: 'extensions', ...initial });
const withExt = (disk: 'installing' | 'fails' | 'none', log?: string, orbstack: 'ok' | 'checking' = 'ok') => {
  const list = extensions(orbstack, 'ok', 'fails', disk);
  list[3]!.log = log;
  return office({ extensions: list });
};
const settingsTab = (name: string, more: Partial<State> = {}, first = working, initial: WindowInitial = {}) =>
  win(name, winState(first, more), { tab: 'settings', ...initial });
const claude = (name: string, more: Partial<State['claude']> = {}, initial: WindowInitial = {}) =>
  win(name, claudeState(more), { view: 'claude', ...initial });

const windows: Scene[] = [
  overview('Overview'),
  jobsTab('Jobs'),
  extTab('Extensions'),
  settingsTab('Settings'),
  claude('Claude'),
  overview('WinIdle', done),
  win('WinEmpty', state({ macs: [empty, studio(), bedroom()] })),
  overview('WinMaintenance', office({ mode: 'maintenance', maintenanceUntil: at(14, 18) })),
  win('WinResume', state({ macs: [working, studio({ mode: 'maintenance', maintenanceUntil: at(14, 18) }), bedroom()] }), { mac: 'studio', dialog: dialog('resume', { mac: 'studio' }) }),
  overview('WinLid', lid),
  overview('WinCharger', office({ mode: 'stopped', onCharger: false, jobs: jobs('interrupted', 'charger'), stats: stats(false) })),
  overview('WinNoAnswer', working, { mac: 'bedroom' }),
  win('WinChecking', state({ macs: [working, studio(), bedroom({ mode: 'checking' })] }), { mac: 'bedroom' }),
  overview('WinNoGuard', office({ mode: 'unprotected', jobs: jobs('succeeded') })),

  overview('WinNewJob', done, { dialog: newJob('') }),
  overview('WinCopying', done, { dialog: newJob('npm ci && npm test', { busy: 'Copying my-project to office', pending: true }) }),
  overview('WinCopyFail', done, { dialog: newJob('npm ci && npm test', { error: 'The connection dropped while copying. Nothing was started.' }) }),
  jobsTab('WinCancel', working, { dialog: dialog('cancel', { job: 'a1' }) }),
  jobsTab('WinCancelling', office({ jobs: jobs('cancelling') })),
  jobsTab('WinJobDone', done),
  jobsTab('WinJobFailed', done, { job: 'a3' }),
  jobsTab('WinJobStopped', done, { job: 'a4' }),
  jobsTab('WinPull', done, { dialog: pull() }),
  jobsTab('WinPulling', done, { dialog: pull({ busy: 'Copying dist to your Mac', pending: true }) }),
  jobsTab('WinPullFail', done, { dialog: pull({ error: 'There is no dist in the copy of my-project on office.' }) }),
  jobsTab('WinPulled', done, { toast: 'dist is now in ~/code/my-project' }),
  jobsTab('WinClean', done, { dialog: dialog('clean') }),
  win('WinJobsEmpty', state({ macs: [empty, studio(), bedroom()] }), { tab: 'jobs' }),
  jobsTab('WinJobsAway', working, { mac: 'bedroom' }),

  extTab('WinExtPassword', working, { dialog: password() }),
  extTab('WinExtWrong', working, { dialog: password({ error: 'That password is not right for the user jobs.' }) }),
  extTab('WinExtInstalling', withExt('installing', 'Creating a 20 GB volume\nMoving project copies to it')),
  extTab('WinExtFail', withExt('fails', 'Only 18 GB free. 30 GB are needed, to leave 10 GB for the owner.')),
  extTab('WinExtChecking', withExt('none', undefined, 'checking')),
  extTab('WinExtCreate', working, { dialog: create('node') }),
  extTab('WinExtBadName', working, { dialog: create('Node 22', { error: 'Use lowercase letters, digits and dashes.' }) }),
  extTab('WinExtCreated', working, { toast: 'Created node.sh. Edit it, then install it here.' }),
  extTab('WinExtStopped', lid),
  extTab('WinExtAway', working, { mac: 'bedroom' }),

  settingsTab('WinUpChecking', update({ state: 'checking' })),
  settingsTab('WinUpNew', update({ state: 'new', latest: '0.5.1' })),
  settingsTab('WinUpDown', update({ state: 'downloading', latest: '0.5.1' })),
  settingsTab('WinUpFail', update({ state: 'failed', latest: '0.5.1', error: 'signature' })),
  settingsTab('WinMacUpdating', {}, office({ versionState: 'updating', version: '0.4.0' })),
  settingsTab('WinMacUpFail', {}, office({ versionState: 'failed', version: '0.4.0' })),
  settingsTab('WinNotify', { app: { ...state().app, settings: { ...state().app.settings, notifyBlocked: true } } }),
  settingsTab('WinRemove', {}, working, { dialog: dialog('remove') }),

  claude('WinMcpConnect', {}, { dialog: dialog('connect', { mac: '' }) }),
  claude('WinMcpRestart', { desktop: 'restart' }),
  claude('WinMcpOn', { desktop: 'on' }),
  claude('WinMcpTesting', { desktop: 'testing' }),
  claude('WinMcpTested', { desktop: 'on' }, { toast: 'The MCP server answered with 3 Macs' }),
  claude('WinMcpMoved', { desktop: 'moved' }),
  claude('WinMcpBad', { desktop: 'bad' }),
  claude('WinMcpMissing', { desktop: 'missing', code: 'missing' }),
  claude('WinMcpOff', { desktop: 'on' }, { dialog: dialog('disconnect', { mac: '' }) }),
  claude('WinMcpOther', {}, { dialog: dialog('other', { mac: '' }) }),
  claude('WinMcpCopied', {}, { dialog: dialog('other', { mac: '', copied: true }) }),
  claude('WinMcpToken', {}, { dialog: token() }),
  claude('WinMcpBadToken', {}, { dialog: token({ error: 'Claude refused that token. Create another one and paste it whole.' }) }),
];

// Adding a Mac.

const item = (id: string, s: SetupState['items'][number]['state'], more = {}) => ({ id, state: s, ...more });
const prepared = [item('key', 'done'), item('access', 'done')];
const typed: SetupInitial = { address: 'jobs@office-mac.local', alias: 'office' };

function add(name: string, step?: SetupState, initial: SetupInitial = typed): Scene {
  const s = state({ macs: [], setup: step });
  return scene(name, 760, 640, s, <Setup state={s} initial={initial} onDone={() => {}} />);
}

const setups: Scene[] = [
  add('Setup'),
  add('SetupBadAddress', undefined, { address: 'office-mac.local', alias: 'office', error: 'badaddress' }),
  add('SetupTaken', undefined, { ...typed, alias: 'studio', error: 'taken' }),
  add('SetupConnecting', undefined, { ...typed, connecting: true }),
  add('SetupUnreachable', undefined, { ...typed, error: 'unreachable' }),
  add('SetupVerify', setup('verify')),
  add('SetupWrong', setup('verify'), { ...typed, error: 'password' }),
  add('SetupNotAdmin', setup('verify'), { ...typed, error: 'notadmin' as ErrorCode }),
  add('SetupChanged', setup('changed')),
  add('SetupPreparing', setup('preparing', { items: [...prepared, item('guard', 'working')] })),
  add('SetupPrepFail', setup('preparing', { items: [...prepared, item('guard', 'failed', { error: 'connection' })] })),
  add('SetupSoftware', setup('software')),
  add('SetupInstalling', setup('installing', { items: [item('orbstack', 'done'), item('disk-limit', 'working')] })),
  add('SetupSoftFail', setup('installing', { items: [item('orbstack', 'done'), item('disk-limit', 'failed', { error: 'space', detail: 'Only 18 GB free. 30 GB are needed, to leave 10 GB for the owner.' })] })),
  add('SetupDone', setup('done', { items: [...prepared, item('guard', 'done'), item('orbstack', 'done'), item('disk-limit', 'done')] })),
];

export const scenes: Scene[] = [...popovers, ...windows, ...setups, scene('Controls', 1100, 460, state(), <Controls />)];

// Several jobs on one Mac.
const first = test()[0]!;
const second = job('b1', 'python train.py --epochs 20', 'classifier', 'running', 4);
const waitingWhy = 'needs 2 GB of memory and 1 GB is free';
const third = { ...queued('w1', 'waiting', waitingWhy, 3), command: 'go test -race ./...' };
const held = { ...queued('p1', 'paused', 'memory is short', 9), command: 'docker build .' };
const later = (name: string, command: string) => ({ ...queued(name, 'waiting', waitingWhy, 1), command });
const queueOf = (list: Job[]) => office({ jobs: list, versionState: 'current', version: '0.5.0' });
const two = queueOf([third, second, first]);
const paused = queueOf([held, first]);
const many = queueOf([later('w3', 'npm run lint'), later('w2', 'npm run build'), third, held, first]);
const popQueue = (name: string, from: ReturnType<typeof office>) => pop(name, popState(popOffice({ jobs: from.jobs, versionState: 'current' })));

// Container jobs: one running, one waiting with a long image name.
const boxed = { ...first, image: 'node:22' };
const boxedLater = { ...queued('w4', 'waiting', 'memory is short', 2), command: 'make image', image: 'registry.example.com/acme-team/builder:2.4' };
const containers = queueOf([boxedLater, boxed]);
const boxedDone = queueOf([{ ...boxed, state: 'succeeded', ended: at(13, 18) }]);
const runAgain = dialog('newjob', { values: { folder: '~/code/my-project', cmd: 'npm ci && npm test' }, like: { image: 'node:22' } });

// Additions to the design: container jobs, the queue, and software the guard stopped. No board
// to compare with.
const stoppedOffice = office({ extensions: extensions('stopped', 'ok', 'ok', 'ok') });

// More jobs than arms, long names, and one Mac in each state.
const crowd = (n: number) => queueOf(Array.from({ length: n }, (_, i) => (
  i < 4 ? job(`c${i}`, `make part-${i + 1}`, 'my-project', 'running', 3 * i + 1)
  : i === 4 ? held
  : { ...later(`c${i}`, `make part-${i + 1}`), queued: at(13, i) })));
const longImage = 'registry.example.com/acme-team/builder-with-a-very-long-name:22.1.0-bookworm-slim';
const long = queueOf([
  { ...held, command: 'python train.py --config configs/baseline-with-a-long-name.yaml --epochs 20 --seed 7', image: longImage },
  { ...first, command: 'pnpm turbo run build --filter=storefront-web --concurrency=4 --output-logs=new-only', image: longImage },
]);
const manyMacs = state({ macs: [
  office({ versionState: 'current', version: '0.5.0', jobs: two.jobs }), studio(), bedroom(),
  mac('garage', { mode: 'unprotected' }), mac('attic', { mode: 'outdated' }), mac('cellar', { mode: 'keychanged' }), mac('kitchen', { mode: 'checking' }),
  mac('porch', { mode: 'maintenance', maintenanceUntil: at(14, 18), stats: stats(true), jobs: [first] }), mac('a-mac-with-a-name-that-is-far-too-long'),
] });

export const additions: Scene[] = [
  overview('AddedWinContainer', containers),
  popQueue('AddedPopContainer', containers),
  overview('AddedWinRunAgain', boxedDone, { dialog: runAgain }),
  overview('AddedWinQueue', two),
  overview('AddedWinPaused', paused),
  jobsTab('AddedWinMore', many, { job: 'w1' }),
  overview('AddedWinWaits', two, { toast: `Job waiting on office: ${waitingWhy}` }),
  popQueue('AddedPopQueue', two),
  popQueue('AddedPopPaused', paused),
  popQueue('AddedPopMore', many),
  overview('AddedWinStopped', stoppedOffice),
  extTab('AddedExtStopped', stoppedOffice),
  pop('AddedPopStopped', popState(popOffice({ extensions: stoppedOffice.extensions }))),
  overview('AddedWinEight', crowd(8)),
  overview('AddedWinTwenty', crowd(20)),
  jobsTab('AddedJobsTwenty', crowd(20)),
  popQueue('AddedPopEight', crowd(8)),
  popQueue('AddedPopTwenty', crowd(20)),
  popQueue('AddedPopLong', long),
  overview('AddedWinLong', long),
  pop('AddedPopManyMacs', manyMacs),
  win('AddedWinManyMacs', manyMacs),
];
