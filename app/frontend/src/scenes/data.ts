// The sample Macs of the design, as states the Go side could send.
import type { Extension, ExtensionState, Job, JobState, Mac, Setup, State, Stats } from '../api';

/** A time on the day of the design, local. */
export const at = (h: number, m: number) => new Date(2026, 11, 24, h, m).toISOString();
export const NOW = at(13, 18);
const ago = (min: number) => new Date(Date.parse(NOW) - min * 60000).toISOString();

const busyCpu = [4, 5, 4, 6, 38, 81, 92, 88, 76, 83, 90, 71, 64, 78, 85, 80, 69, 74, 77, 72];
const idleCpu = [5, 4, 6, 4, 5, 7, 4, 5, 4, 6, 5, 4, 4, 5, 7, 5, 4, 5, 4, 4];
const busyMem = [22, 22, 23, 23, 31, 44, 52, 57, 58, 60, 61, 59, 60, 62, 63, 63, 62, 64, 64, 64];
const idleMem = [23, 22, 22, 23, 22, 22, 23, 23, 22, 22, 22, 23, 22, 22, 22, 23, 22, 22, 22, 22];

export const stats = (busy: boolean, diskUsed = 11e9): Stats => ({
  cpuPercent: busy ? 72 : 4, cores: 8, memoryUsed: busy ? 5.1e9 : 1.8e9, memoryTotal: 8 * 2 ** 30,
  diskUsed, diskLimit: 0, diskTotal: 20e9, uptimeSeconds: 2 * 86400 + 4 * 3600,
  cpuHistory: busy ? busyCpu : idleCpu, memoryHistory: busy ? busyMem : idleMem,
});

export function job(name: string, command: string, project: string, state: JobState, minutes: number, more: Partial<Job> = {}): Job {
  const running = state === 'running' || state === 'cancelling';
  return { name, command, project, state, exitCode: state === 'failed' ? 1 : 0, started: ago(minutes), ...(running ? {} : { ended: NOW }), folder: `~/code/${project}`, ...more };
}

export const outputs: Record<string, string> = {
  a1: 'added 412 packages in 48s\nPASS src/parser.test.ts\nPASS src/store.test.ts\nRUNS src/export.test.ts',
  a2: 'epoch 19  loss 0.118\nepoch 20  loss 0.114\nsaved model.pt',
  a3: 'ok    api/store   1.204s\n--- FAIL: TestLogin (0.02s)\n    login_test.go:41: got 401, want 200\nFAIL  api/login   0.318s',
  a4: 'epoch 1  loss 0.942\nepoch 2  loss 0.610',
  a5: 'naming to docker.io/library/api',
  b1: 'epoch 1  loss 0.942\nepoch 2  loss 0.610',
  p1: '#8 [build 3/6] RUN npm ci',
};

/** A paused or a waiting job. A waiting one has not started. */
export function queued(name: string, held: 'paused' | 'waiting', why: string, minutes = 12): Job {
  const waiting = held === 'waiting';
  return {
    name, command: `cmd-${name}`, project: 'api', state: held, why, exitCode: 0,
    started: waiting ? '' : ago(minutes), queued: ago(minutes), folder: '~/code/api',
  } as unknown as Job;
}

export const jobs = (first: JobState = 'running', cause?: Job['cause']): Job[] => [
  job('a1', 'npm ci && npm test', 'my-project', first, 12, { cause }),
  job('a2', 'python train.py --epochs 20', 'classifier', 'succeeded', 108),
  job('a3', 'go test -race ./...', 'api', 'failed', 3),
  job('a4', 'python train.py --epochs 5', 'classifier', 'interrupted', 22, { cause: 'lid' }),
  job('a5', 'docker build .', 'api', 'succeeded', 6),
];

const about: Record<string, [string, string]> = {
  orbstack: ['OrbStack', 'Runs containers, up to 4 GB of memory'],
  ollama: ['Ollama', 'Your extension, runs local models'],
  'claude-code': ['Claude Code', 'Answers questions about this Mac'],
  'disk-limit': ['Disk limit', 'Caps what jobs may store at 20 GB'],
};
export const extension = (name: string, state: ExtensionState, log?: string): Extension => ({
  name, title: about[name]![0], description: about[name]![1], own: name === 'ollama', state, log,
});
export const extensions = (orbstack: ExtensionState, ollama: ExtensionState, claude: ExtensionState, disk: ExtensionState): Extension[] => [
  extension('orbstack', orbstack), extension('ollama', ollama),
  extension('claude-code', claude, claude === 'fails' ? 'claude: command not found' : undefined), extension('disk-limit', disk),
];

export function mac(alias: string, more: Partial<Mac> = {}): Mac {
  return {
    alias, user: 'jobs', address: `${alias}-mac.local`, default: alias === 'office', mode: 'working', lidClosed: true, onCharger: true,
    versionState: 'current', version: '0.5.0', jobs: [], extensions: [], claudeInstalled: false, claudeSignedIn: false, ...more,
  };
}

export const office = (more: Partial<Mac> = {}) => mac('office', { versionState: 'old', version: '0.4.0', claudeSignedIn: true, stats: stats(true), jobs: jobs(), extensions: extensions('ok', 'ok', 'fails', 'none'), ...more });
export const studio = (more: Partial<Mac> = {}) => mac('studio', { mode: 'stopped', lidClosed: false, claudeInstalled: true, stats: stats(false, 2e9), extensions: extensions('none', 'none', 'ok', 'none'), ...more });
export const bedroom = (more: Partial<Mac> = {}) => mac('bedroom', { mode: 'noanswer', versionState: 'unknown', version: undefined, lastSeen: at(9, 40), ...more });

export function state(more: Partial<State> = {}): State {
  return {
    rev: 1, now: NOW, offline: false,
    app: { version: '0.5.0', update: { state: 'current', checkedAt: at(13, 5) }, settings: { autoUpdate: true, openAtLogin: true, notify: true, notifyBlocked: false } },
    macs: [office(), studio(), bedroom()],
    claude: {
      desktop: 'off', code: 'on',
      config: '{\n  "mcpServers": {\n    "tentacles": {\n      "command": "/Applications/Tentacles.app/Contents/MacOS/tentacles",\n      "args": ["mcp"]\n    }\n  }\n}',
    },
    show: { id: 0, view: 'mac' },
    ...more,
  };
}

export function setup(step: Setup['step'], more: Partial<Setup> = {}): Setup {
  return { step, alias: 'office', user: 'jobs', address: 'office-mac.local', fingerprint: 'SHA256:[KEY FINGERPRINT OF THAT MAC]', known: false, items: [], ...more };
}
