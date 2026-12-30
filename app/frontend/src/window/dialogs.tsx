// Every dialog of the window: its words, its fields and what "yes" does.
import { useRef, useState, type ReactNode } from 'react';
import type { Actions, Job, Mac, State } from '../api';
import { useCall } from '../shared/context';
import { Dialog } from '../shared/Dialog';
import { codeOf, errorText } from '../shared/errors';
import { canCancel } from '../shared/jobs';
import { look } from '../shared/modes';
import { Image } from '../shared/Project';
import { extensionTitle } from './extensions';

export type DialogKind = 'newjob' | 'cancel' | 'clean' | 'pull' | 'resume' | 'password' | 'create' | 'remove' | 'connect' | 'disconnect' | 'other' | 'token';

export interface DialogState {
  id: number;
  kind: DialogKind;
  /** The Mac it is about. */
  mac: string;
  values: Record<string, string>;
  /** What a password is for: an extension's name, 'update' or 'repair'. */
  target?: string;
  job?: string;
  /** What "Run again" keeps of the job. */
  like?: Pick<Job, 'image' | 'keep' | 'memoryGB'>;
  /** The service said the lid is open, which the screen did not know. */
  told?: boolean;
  check?: boolean;
  /** What is under way, in words. */
  busy?: string;
  pending?: boolean;
  error?: string;
  copied?: boolean;
}

export type Ask = { kind: DialogKind } & Partial<Omit<DialogState, 'id' | 'kind'>>;

interface Send<K extends keyof Actions> {
  action: K;
  input: Actions[K]['in'];
  busy?: string;
  /** The words for a failure, when they differ from the usual ones. */
  words?: (error: unknown) => string;
  done?: (result: Actions[K]['out']) => void;
}

/** Whether what the dialog was asked about is over, so it must not stay. */
export function isOver(d: DialogState, mac: Mac | undefined, now: string): boolean {
  if (!d.mac) return false;
  if (!mac) return true;
  const job = mac.jobs.find((j) => j.name === d.job);
  const live = look(mac, { now }).live;
  switch (d.kind) {
    case 'cancel': return !job || !canCancel(job);
    case 'pull': return !job;
    case 'clean': return !live || !mac.jobs.length;
    case 'resume': return mac.mode !== 'maintenance' || (!d.told && mac.lidClosed);
    case 'password': {
      // Once sent, the answer decides.
      if (d.pending) return false;
      if (d.target === 'repair') return mac.mode !== 'unprotected';
      if (d.target === 'update') return mac.mode !== 'outdated' && mac.versionState !== 'old' && mac.versionState !== 'failed';
      const state = mac.extensions.find((e) => e.name === d.target)?.state;
      return !look(mac, { now }).runs || !state || state === 'ok' || state === 'installing';
    }
    default: return false;
  }
}

/** The open dialog, and the actions that run behind it. */
export function useDialog(initial: DialogState | undefined, toast: (text: string) => void, context: (mac: string) => { mac?: string; user?: string }) {
  const call = useCall();
  const [dialog, setDialog] = useState(initial);
  const open = useRef<number | undefined>(initial?.id);
  const count = useRef(1);
  // A new job half written, while another dialog asks something over it.
  const draft = useRef<DialogState>();

  const set = (next: DialogState | undefined) => {
    open.current = next?.id;
    setDialog(next);
  };
  const ask = (a: Ask) => {
    toast('');
    if (a.kind === 'newjob') draft.current = undefined;
    else if (dialog?.kind === 'newjob' && !dialog.pending) draft.current = dialog;
    set({ mac: '', values: {}, ...a, id: ++count.current });
  };
  const shut = () => {
    set(draft.current);
    draft.current = undefined;
  };
  /** Closes the dialog and forgets the half-written job too. */
  const drop = () => {
    draft.current = undefined;
    set(undefined);
  };
  const patch = (id: number, more: Partial<DialogState>) => setDialog((d) => (d?.id === id ? { ...d, ...more } : d));

  /** Runs an action that needs no dialog. */
  function run<K extends keyof Actions>(send: Send<K>, mac = '') {
    call(send.action, send.input).then(send.done, (e) => toast(send.words?.(e) ?? errorText(e, context(mac))));
  }

  /** Runs the action of the open dialog, which stays until it has answered. */
  function submit<K extends keyof Actions>(send: Send<K>) {
    const d = dialog!;
    patch(d.id, { busy: send.busy, pending: true, error: '' });
    call(send.action, send.input).then(
      (result) => {
        if (open.current === d.id) shut();
        send.done?.(result);
      },
      (e) => {
        const words = send.words?.(e) ?? errorText(e, context(d.mac));
        if (open.current === d.id) patch(d.id, { busy: '', pending: false, error: words });
        else toast(words);
      },
    );
  }

  return { dialog, ask, shut, drop, patch, run, submit };
}

type Dialogs = ReturnType<typeof useDialog>;

interface Field {
  name: string;
  label: string;
  hint: ReactNode;
  password?: boolean;
}

interface Spec {
  title: string;
  text: string;
  code?: string;
  fields?: Field[];
  check?: string;
  error?: string;
  no?: string;
  yes: string;
  off?: boolean;
  go: () => void;
}

interface Props {
  dialogs: Dialogs;
  state: State;
  mac?: Mac;
  job?: Job;
  toast: (text: string) => void;
  /** A new job started: show it. */
  started: (job: string) => void;
  /** A part of the page, not a box over it. */
  inline?: boolean;
}

export function DialogView({ dialogs, state, mac, job, toast, started, inline }: Props) {
  const { dialog: d, shut, patch, run, submit } = dialogs;
  if (!d) return null;
  const v = d.values;
  const alias = d.mac;
  const user = mac?.user ?? '';

  const spec = ((): Spec => {
    switch (d.kind) {
      case 'newjob': {
        const project = (v.folder ?? '').split('/').filter(Boolean).pop() ?? '';
        return {
          title: `New job on ${alias}`,
          text: 'The folder is copied there without .git, .env files, node_modules and ignored files.',
          fields: [
            { name: 'folder', label: 'Project folder', hint: 'On your Mac' },
            {
              name: 'cmd', label: 'Command',
              hint: d.like?.image ? <>Runs in that folder, in a container of <Image name={d.like.image} /></> : 'Runs in that folder, such as npm ci && npm test',
            },
          ],
          yes: 'Start job',
          off: !v.folder || !v.cmd,
          go: () => submit({
            action: 'startJob',
            input: { mac: alias, folder: v.folder!, command: v.cmd!, ...d.like },
            busy: `Copying ${project} to ${alias}`,
            words: (e) => (codeOf(e) === 'connection' ? 'The connection dropped while copying. Nothing was started.' : errorText(e, { mac: alias, user })),
            done: (r) => {
              // The answer says whether it had to wait, and why.
              started(r.job);
              toast(r.state === 'waiting' ? `Job waiting on ${alias}${r.why ? `: ${r.why}` : ''}` : `Job started on ${alias}`);
            },
          }),
        };
      }
      case 'cancel':
        return {
          title: 'Cancel this job?', text: job?.state === 'waiting' ? 'It has not started. It leaves the queue.' : `It stops now. Its output and files stay on ${alias}.`, no: 'Keep running', yes: 'Cancel job',
          go: () => { shut(); run({ action: 'cancelJob', input: { mac: alias, job: d.job! } }, alias); },
        };
      case 'clean': {
        // A current Mac keeps live jobs out of a clean; an older one is not asked while one runs.
        const busy = mac?.versionState !== 'current' && mac?.jobs.some((j) => j.state === 'running' || j.state === 'cancelling');
        return {
          title: 'Clean finished jobs?',
          text: `Deletes the list and its output from ${alias}. This cannot be undone.`,
          check: 'Also delete project copies and their results',
          error: busy ? 'Wait for the running job, or cancel it first.' : '',
          yes: 'Clean',
          off: busy,
          go: () => submit({ action: 'cleanJobs', input: { mac: alias, projects: !!d.check }, done: () => toast('Finished jobs deleted') }),
        };
      }
      case 'pull': {
        const folder = job?.folder || v.folder || '';
        const project = job?.project ?? '';
        return {
          title: 'Bring files back',
          text: 'Replaces files of the same name in your project.',
          fields: [
            ...(job?.folder ? [] : [{ name: 'folder', label: 'Project folder', hint: 'On your Mac' }]),
            { name: 'path', label: 'File or folder', hint: 'Inside the project, such as dist or model.pt' },
          ],
          yes: 'Bring back',
          off: !v.path || !folder,
          go: () => submit({
            action: 'pull',
            input: { mac: alias, job: d.job!, folder, path: v.path! },
            busy: `Copying ${v.path} to your Mac`,
            words: (e) => errorText(e, { mac: alias, user, path: v.path, project }),
            done: (r) => toast(`${v.path} is now in ${r.folder}`),
          }),
        };
      }
      case 'resume':
        return {
          title: 'End maintenance now?',
          text: `The lid of ${alias} is open. Everything the user ${user} has open there closes, with any unsaved work.`,
          no: 'Not now', yes: 'End maintenance',
          go: () => { shut(); run({ action: 'resume', input: { mac: alias, confirmed: true } }, alias); },
        };
      case 'password': {
        const target = d.target!;
        const what = target === 'update' ? 'update tentacles' : target === 'repair' ? 'start the guard again' : `install ${extensionTitle(mac, target)}`;
        return {
          title: `Password of the user ${user}`,
          text: `Needed on ${alias} to ${what}. Used once and never saved.`,
          fields: [{ name: 'pw', label: 'Password', hint: '', password: true }],
          yes: 'Continue',
          off: !v.pw,
          go: () => {
            const password = v.pw!;
            patch(d.id, { values: { pw: '' } });
            if (target === 'update' || target === 'repair') submit({ action: 'updateMac', input: { mac: alias, password } });
            else submit({ action: 'installExtension', input: { mac: alias, name: target, password } });
          },
        };
      }
      case 'create':
        return {
          title: 'Create an extension',
          text: 'Starts a script with two parts: check, which says if the software works, and install.',
          fields: [{ name: 'name', label: 'Name', hint: 'Such as node or postgres' }],
          yes: 'Create',
          off: !v.name,
          go: () => submit({ action: 'createExtension', input: { name: v.name! }, done: (r) => toast(`Created ${r.file.split('/').pop()}. Edit it, then install it here.`) }),
        };
      case 'remove':
        return {
          title: `Remove ${alias} from the list?`,
          text: 'The guard and the software stay on that Mac. To add it again, you need only its address.',
          yes: 'Remove',
          go: () => { shut(); run({ action: 'removeMac', input: { mac: alias } }, alias); },
        };
      case 'connect':
        return {
          title: 'Connect Claude Desktop?',
          text: 'Adds the tentacles MCP server to its configuration. A copy of the file is kept, and other servers in it stay as they are. Claude Desktop has to restart afterwards.',
          yes: 'Connect',
          go: () => submit({ action: 'connectDesktop', input: {}, busy: 'Changing the configuration' }),
        };
      case 'disconnect':
        return {
          title: 'Disconnect Claude Desktop?',
          text: 'Removes only tentacles from its configuration. Running jobs go on.',
          yes: 'Disconnect',
          go: () => submit({ action: 'disconnectDesktop', input: {}, done: () => toast('Disconnected. Restart Claude Desktop to finish.') }),
        };
      case 'other':
        return {
          title: 'Connect another app',
          text: 'Paste this where the app keeps its MCP servers.',
          code: state.claude.config,
          no: 'Close',
          yes: d.copied ? 'Copied' : 'Copy',
          go: () => run({ action: 'copy', input: { text: state.claude.config }, done: () => patch(d.id, { copied: true }) }),
        };
      case 'token':
        return {
          title: `Sign in on ${alias}`,
          text: `Run this in Terminal on your Mac and paste what it prints. The token is stored only on ${alias}, in a file that its administrators can read.`,
          code: 'claude setup-token',
          fields: [{ name: 'token', label: 'Token', hint: 'It gives access to your Claude account', password: true }],
          yes: 'Sign in',
          off: !v.token,
          go: () => {
            const token = v.token!;
            patch(d.id, { values: { token: '' } });
            submit({ action: 'signIn', input: { mac: alias, token }, busy: 'Checking the token', done: () => toast(`Claude can now ask ${alias}`) });
          },
        };
    }
  })();

  const error = d.error || spec.error;
  const off = spec.off || d.pending;
  return (
    <Dialog key={d.id} title={spec.title} onClose={shut} inline={inline}>
      <p>{spec.text}</p>
      {spec.code && <div className="code mono">{spec.code}</div>}
      {spec.fields?.map((f) => (
        <div className="dfield" key={f.name}>
          <label htmlFor={`f-${f.name}`}>{f.label}</label>
          <input
            id={`f-${f.name}`}
            className={d.error ? 'field bad' : 'field'}
            type={f.password ? 'password' : 'text'}
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            value={v[f.name] ?? ''}
            disabled={!!d.busy}
            onChange={(e) => patch(d.id, { values: { ...v, [f.name]: e.target.value }, error: '' })}
            onKeyDown={(e) => e.key === 'Enter' && !off && spec.go()}
          />
          <span>{f.hint}</span>
        </div>
      ))}
      {spec.check && (
        <div className="dcheck">
          <input type="checkbox" id="dcheck" checked={!!d.check} onChange={() => patch(d.id, { check: !d.check })} />
          <label htmlFor="dcheck">{spec.check}</label>
        </div>
      )}
      {d.busy && (
        <div className="progress" role="status">
          <span>{d.busy}</span>
          <span className="track"><span /></span>
        </div>
      )}
      {error && <p className="derror" role="alert">{error}</p>}
      <div className="dbuttons">
        {!inline && <button type="button" className="btn" onClick={shut}>{spec.no ?? 'Cancel'}</button>}
        <button type="button" className="btn pri" disabled={off} onClick={spec.go}>{spec.yes}</button>
        {inline && <button type="button" className="btn" onClick={shut}>{spec.no ?? 'Cancel'}</button>}
      </div>
    </Dialog>
  );
}
