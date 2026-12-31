// The Go side is internal/desktop/state.go and internal/desktop/http.go. Keep
// the names equal.

export type Mode = 'working' | 'maintenance' | 'stopped' | 'noanswer' | 'checking' | 'unprotected' | 'outdated' | 'keychanged';
export type JobState = 'running' | 'cancelling' | 'cancelled' | 'succeeded' | 'failed' | 'interrupted' | 'waiting' | 'paused';
export type ExtensionState = 'unknown' | 'ok' | 'fails' | 'none' | 'checking' | 'installing' | 'stopped';
export type Tab = 'overview' | 'jobs' | 'extensions' | 'settings';

export interface State {
  rev: number;
  now: string;
  offline: boolean;
  uselessCable?: boolean; // a cable to another Mac makes no network
  app: {
    version: string;
    update: {
      state: 'current' | 'checking' | 'new' | 'downloading' | 'updated' | 'failed';
      latest?: string;
      checkedAt?: string;
      error?: 'signature' | 'network' | 'other';
    };
    settings: Settings;
  };
  macs: Mac[];
  claude: {
    desktop: 'off' | 'restart' | 'on' | 'testing' | 'moved' | 'bad' | 'missing';
    code: 'off' | 'on' | 'missing';
    config: string;
  };
  setup?: Setup;
  show: { id: number; view: 'mac' | 'claude' | 'setup'; mac?: string; tab?: Tab; job?: string; dialog?: 'newjob' | 'repair' };
}

export interface Settings {
  autoUpdate: boolean;
  openAtLogin: boolean;
  notify: boolean;
  notifyBlocked: boolean;
}

export interface Mac {
  alias: string;
  user: string;
  address: string;
  default: boolean;
  mode: Mode;
  lidClosed: boolean;
  onCharger: boolean;
  maintenanceUntil?: string;
  connection?: 'cable' | 'wifi' | 'network'; // how it last answered
  lastSeen?: string;
  version?: string;
  versionState: 'unknown' | 'current' | 'old' | 'updating' | 'failed';
  stats?: Stats;
  jobs: Job[];
  extensions: Extension[];
  claudeInstalled: boolean;
  claudeSignedIn: boolean;
}

export interface Stats {
  cpuPercent: number;
  cores: number;
  memoryUsed: number;
  memoryTotal: number;
  diskUsed: number;
  diskLimit: number;
  diskTotal: number;
  uptimeSeconds: number;
  cpuHistory: number[];
  memoryHistory: number[];
}

export interface Job {
  name: string;
  command: string;
  project: string;
  state: JobState;
  exitCode: number;
  cause?: 'lid' | 'charger';
  started: string; // empty while waiting
  ended?: string;
  folder?: string;
  why?: string; // why it waits or is paused: a sentence without its full stop, shown as is
  queued?: string;
  ownFolder?: boolean; // its results are in a copy of its own
  image?: string; // a container job's image; absent for a plain job
  keep?: boolean; // its container stays until the jobs are cleared
  memoryGB?: number; // what was asked for; absent when the Mac guessed
}

export interface Extension {
  name: string;
  title: string;
  description: string;
  own: boolean;
  state: ExtensionState;
  log?: string;
}

export interface Setup {
  step: 'verify' | 'changed' | 'preparing' | 'software' | 'installing' | 'done';
  alias: string;
  user: string;
  address: string;
  fingerprint?: string;
  known: boolean;
  items: { id: string; state: 'waiting' | 'working' | 'done' | 'failed'; error?: 'connection' | 'space' | 'download' | 'other'; detail?: string }[];
}

export type ErrorCode =
  | 'password' // wrong password
  | 'notadmin' // the user cannot administer that Mac
  | 'badaddress' | 'badname' | 'taken' | 'unreachable' | 'keychanged' // adding a Mac
  | 'connection' // dropped or never made
  | 'busy' // a job is already running there
  | 'blocked' // the Mac is stopped or unprotected
  | 'nofolder' | 'badpath' | 'missingpath' // project folder, file to bring back
  | 'badtoken' | 'badconfig'
  | 'expired' // the password of a setup is no longer held
  | 'lidopen' // ending maintenance with the lid open needs a yes
  | 'failed'; // anything else: show the message

export class ApiError extends Error {
  constructor(public code: ErrorCode, message: string) { super(message); }
}

// Every action. It resolves when the action has finished, and what changed
// shows up in the state.
export interface Actions {
  refresh: { in: { mac?: string }; out: {} };
  pause: { in: { mac: string }; out: {} }; // maintenance for 1 hour
  resume: { in: { mac: string; confirmed?: boolean }; out: {} }; // ends maintenance
  output: { in: { mac: string; job: string }; out: { text: string } }; // the last 200 lines
  // A job that does not fit waits its turn: state and why say so.
  startJob: { in: { mac: string; folder: string; command: string; memoryGB?: number; image?: string; keep?: boolean }; out: { job: string; state: JobState; why?: string } };
  cancelJob: { in: { mac: string; job: string }; out: {} };
  pull: { in: { mac: string; job: string; folder: string; path: string }; out: { folder: string } };
  cleanJobs: { in: { mac: string; projects: boolean }; out: {} };
  checkExtensions: { in: { mac: string; name?: string }; out: {} };
  installExtension: { in: { mac: string; name: string; password: string }; out: {} };
  createExtension: { in: { name: string }; out: { file: string } };
  updateMac: { in: { mac: string; password: string }; out: {} }; // also repairs the guard
  removeMac: { in: { mac: string }; out: {} };
  checkUpdate: { in: {}; out: {} };
  installUpdate: { in: {}; out: {} };
  setSettings: { in: Partial<Omit<Settings, 'notifyBlocked'>>; out: {} };
  openNotificationSettings: { in: {}; out: {} };
  connectDesktop: { in: {}; out: {} }; // also repairs a moved command
  disconnectDesktop: { in: {}; out: {} };
  restartDesktop: { in: {}; out: {} };
  testDesktop: { in: {}; out: { macs: number } };
  showDesktopConfig: { in: {}; out: {} }; // in Finder
  connectCode: { in: {}; out: {} };
  disconnectCode: { in: {}; out: {} };
  lookForClaude: { in: {}; out: {} };
  signIn: { in: { mac: string; token: string }; out: {} };
  setupConnect: { in: { address: string; alias: string }; out: {} };
  setupStop: { in: {}; out: {} }; // forgets the setup and its password
  setupPrepare: { in: { password: string }; out: {} };
  setupInstall: { in: { extensions: string[] }; out: {} };
  setupFinish: { in: {}; out: {} };
  openWindow: { in: { view: 'mac' | 'claude' | 'setup'; mac?: string; tab?: Tab; job?: string; dialog?: 'newjob' | 'repair' }; out: {} };
  closePopover: { in: {}; out: {} };
  popoverHeight: { in: { height: number }; out: {} };
  copy: { in: { text: string }; out: {} };
}

export async function call<K extends keyof Actions>(action: K, input: Actions[K]['in']): Promise<Actions[K]['out']> {
  const r = await fetch('/api/' + action, { method: 'POST', body: JSON.stringify(input) });
  const body = await r.json();
  if (!r.ok) throw new ApiError(body.code ?? 'failed', body.message ?? 'Something went wrong.');
  return body;
}

// getState answers at once when the state is newer than since, or waits up to
// 20 seconds for a change.
export async function getState(since: number, signal?: AbortSignal): Promise<State> {
  const r = await fetch('/api/state?since=' + since, { signal });
  if (!r.ok) throw new ApiError('failed', 'The app did not answer.');
  return r.json();
}
