import { useEffect, useRef, useState } from 'react';
import type { ErrorCode, Setup as SetupState, State } from '../api';
import { useCall } from '../shared/context';
import { codeOf, errorText } from '../shared/errors';
import { stripAnsi } from '../shared/format';
import { Octo } from '../shared/Octo';

export interface SetupInitial {
  address?: string;
  alias?: string;
  error?: ErrorCode;
  connecting?: boolean;
}

interface Props {
  state: State;
  initial?: SetupInitial;
  /** Back to where the person was, while nothing has started. */
  onLeave?: () => void;
  onDone: (view: 'mac' | 'claude', alias: string) => void;
}

/** The software the app can name before the Mac exists. */
const builtin = [
  { name: 'orbstack', title: 'OrbStack', description: 'Runs containers. Free for personal use only', on: true },
  { name: 'disk-limit', title: 'Disk limit', description: 'Caps what jobs may store at 20 GB', on: true },
  { name: 'claude-code', title: 'Claude Code', description: 'Answers questions about that Mac', on: false },
];
const basics = ['key', 'access', 'guard'];
const download = 'The download stopped. Check the network there.';
const dropped = 'The connection dropped. What is done stays, and trying again is safe.';

const icons = {
  done: { path: 'M5 13l4.500 4.500L19 7', state: '' },
  working: { path: 'M12 4a8 8 0 1 0 8 8', state: 'Working on it' },
  waiting: { path: 'M7 12h10', state: '' },
  failed: { path: 'M12 6v8M12 18.500v.010', state: 'Failed' },
};

interface Row {
  key: string;
  text: string;
  state: keyof typeof icons;
  why?: string;
}

function Steps({ rows }: { rows: Row[] }) {
  return (
    <ul className="steps">
      {rows.map((r) => (
        <li key={r.key} className={r.state}>
          <svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round">
            <path d={icons[r.state].path} />
          </svg>
          <span>
            <span>{r.text}</span>
            {r.state === 'failed' && r.why && <span className="why">{r.why}</span>}
          </span>
          <span>{icons[r.state].state}</span>
        </li>
      ))}
    </ul>
  );
}

interface FieldProps {
  id: string;
  label: string;
  value: string;
  hint: string;
  bad?: boolean;
  disabled?: boolean;
  password?: boolean;
  change: (v: string) => void;
  enter: () => void;
}

function Field({ id, label, value, hint, bad, disabled, password, change, enter }: FieldProps) {
  return (
    <div className="sfield">
      <label htmlFor={id}>{label}</label>
      <input
        id={id} className={bad ? 'field bad' : 'field'} type={password ? 'password' : 'text'} value={value} disabled={disabled}
        autoComplete="off" autoCapitalize="off" spellCheck={false}
        onChange={(e) => change(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && enter()}
      />
      <span className={bad ? 'c-amber' : 'c-mute'}>{hint}</span>
    </div>
  );
}

export function Setup({ state, initial = {}, onLeave, onDone }: Props) {
  const call = useCall();
  const setup: SetupState | undefined = state.setup;
  const [address, setAddress] = useState(initial.address ?? '');
  const [alias, setAlias] = useState(initial.alias ?? '');
  const [password, setPassword] = useState('');
  const [error, setError] = useState<{ code: ErrorCode; words: string } | undefined>(
    initial.error && { code: initial.error, words: '' },
  );
  const [connecting, setConnecting] = useState(!!initial.connecting);
  const [picks, setPicks] = useState<Record<string, boolean>>({});
  const [skipped, setSkipped] = useState(false);
  // The request under way, and whether the last one has ended.
  const [pending, setPending] = useState<'prepare' | 'install'>();
  const [ended, setEnded] = useState(false);
  const [retype, setRetype] = useState(false);
  // Stop and Back make a late answer of the earlier request count for nothing.
  const attempt = useRef(0);

  const own = state.macs.flatMap((m) => m.extensions).filter((e) => e.own);
  const offered = [...builtin, ...[...new Map(own.map((e) => [e.name, e])).values()].map((e) => ({ ...e, on: false }))];
  const titleOf = (id: string) => offered.find((o) => o.name === id)?.title ?? id;
  const checked = (name: string, on: boolean) => picks[name] ?? on;
  const picked = offered.filter((o) => checked(o.name, o.on)).map((o) => o.name);

  const items = setup?.items ?? [];
  const failed = items.some((i) => i.state === 'failed');
  const reported = skipped ? 'done' : setup?.step ?? 'address';
  // An expired password is typed again, where it was first typed.
  const step = retype && ['preparing', 'software', 'installing'].includes(reported) ? 'verify' : reported;
  const at = step === 'address' && connecting ? 'connecting' : step;
  const user = setup?.user ?? (address.includes('@') ? address.split('@')[0]! : 'jobs');
  const host = setup?.address ?? address.slice(address.indexOf('@') + 1);
  const name = setup?.alias ?? alias;

  const send = (action: () => Promise<unknown>, kind?: 'prepare' | 'install') => {
    const mine = ++attempt.current;
    const over = () => {
      setConnecting(false);
      setPending(undefined);
    };
    setError(undefined);
    setEnded(false);
    setPending(kind);
    return action().then(
      () => {
        if (mine !== attempt.current) return;
        over();
        setEnded(true);
      },
      (e) => {
        if (mine !== attempt.current) return;
        over();
        // Busy means the work goes on.
        setEnded(codeOf(e) !== 'busy');
        setRetype(codeOf(e) === 'expired');
        setError({ code: codeOf(e), words: errorText(e, { mac: name, user }) });
      },
    );
  };
  const connect = () => {
    if (at !== 'address' || !address || !alias) return;
    setConnecting(true);
    void send(() => call('setupConnect', { address, alias }));
  };
  const reset = () => {
    attempt.current++;
    setConnecting(false);
    setPassword('');
    setError(undefined);
    setSkipped(false);
    setPending(undefined);
    setRetype(false);
    void call('setupStop', {}).catch(() => {});
  };
  // An empty password means the one the app still holds for this setup.
  const prepare = (pw: string) => {
    setPassword('');
    setRetype(false);
    void send(() => call('setupPrepare', { password: pw }), 'prepare');
  };
  const install = (extensions: string[]) => void send(() => call('setupInstall', { extensions }), 'install');
  const finish = (view: 'mac' | 'claude') => {
    void call('setupFinish', {}).catch(() => {});
    onDone(view, name);
  };

  // Cancel and Escape, while step 1 is all there is.
  const leave = step === 'address' && onLeave
    ? () => {
      if (connecting) reset();
      onLeave();
    }
    : undefined;

  useEffect(() => {
    if (!leave) return;
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') leave();
    };
    document.addEventListener('keydown', key);
    return () => document.removeEventListener('keydown', key);
  });

  // An error belongs to its step: none follows the setup forward.
  useEffect(() => {
    if (step === 'software' || step === 'done') setError(undefined);
  }, [step]);

  // A new step takes the focus, so VoiceOver reads its title.
  const heading = useRef<HTMLHeadingElement>(null);
  const shownStep = at === 'connecting' ? 'address' : at;
  const lastStep = useRef(shownStep);
  useEffect(() => {
    if (lastStep.current === shownStep) return;
    lastStep.current = shownStep;
    heading.current?.focus();
  }, [shownStep]);

  const addressStep = at === 'address' || at === 'connecting';
  const confirm = at === 'verify';
  const running = at === 'preparing' || at === 'installing';
  const n = addressStep ? 1 : at === 'software' || at === 'installing' ? 3 : at === 'done' ? 4 : 2;
  const title = addressStep ? 'Reach the other Mac'
    : { verify: 'Is this the right Mac?', changed: 'This may not be the same Mac', preparing: `Preparing ${name}`, software: 'Add software, if your jobs need it', installing: 'Installing software', done: `${name} is ready` }[at];

  const code = error?.code;
  const fieldError = code === 'badaddress' || code === 'badname' || code === 'taken';
  const box = at === 'changed'
    ? { title: `The key of ${host} changed`, text: 'This happens when macOS was reinstalled there. It also happens when another computer is posing as that Mac. Ask its owner before going on.' }
    : !error || fieldError ? undefined
    : code === 'unreachable' ? { title: `${host} did not answer`, text: `Check that it is awake, on this network, and that Remote Login is on for ${user}.` }
    : code === 'expired' ? { title: 'The password is not kept for long. Type it again.', text: '' }
    : code === 'password' ? { title: 'That password was refused', text: `Check the password, and that Remote Login allows the user ${user}.` }
    : code === 'notadmin' ? { title: `${user} is not an administrator there`, text: 'In Users & Groups on that Mac, allow this user to administer it. Then try again.' }
    : failed ? undefined
    : { title: error.words, text: '' };

  const why = (error_: string | undefined, detail: string | undefined) =>
    error_ === 'connection' ? dropped : error_ === 'download' ? download : stripAnsi(detail ?? '') || 'Something went wrong.';

  const rows: Row[] | undefined =
    at === 'preparing' ? basics.map((id) => {
      const item = items.find((i) => i.id === id);
      const text = { key: 'Create a key on your Mac', access: `Let that key in, and turn off password login for ${user}`, guard: 'Install the guard' }[id]!;
      return { key: id, text, state: item?.state ?? 'waiting', why: why(item?.error, item?.detail) };
    })
    : at === 'installing' ? items.filter((i) => !basics.includes(i.id)).map((i) => ({ key: i.id, text: titleOf(i.id), state: i.state, why: why(i.error, i.detail) }))
    : at === 'done' ? [
      { key: 'key', text: 'Your Mac connects with its own key', state: 'done' },
      { key: 'guard', text: 'The guard is watching the lid and the charger', state: 'done' },
      ...items.filter((i) => !basics.includes(i.id) && i.state === 'done').map((i) => ({ key: i.id, text: `${titleOf(i.id)} works`, state: 'done' as const })),
      { key: 'claude', text: 'Claude Code on your Mac can send it jobs', state: 'done' },
    ] : undefined;

  // Stopping ends the whole setup, so nothing is offered while a part still goes.
  const going = items.some((i) => i.state === 'working' || (i.state === 'waiting' && !ended));
  const stopped = running && !going && (failed || !!error);
  const next: { label: string; off?: boolean; go: () => void } | undefined =
    addressStep ? { label: at === 'connecting' ? 'Connecting' : code === 'unreachable' ? 'Try again' : 'Connect', off: at === 'connecting' || !address || !alias, go: connect }
    : confirm ? { label: 'Trust and prepare', off: !password || pending === 'prepare', go: () => prepare(password) }
    : at === 'preparing' && stopped ? { label: 'Try again', off: pending === 'prepare', go: () => prepare('') }
    : at === 'software' ? { label: picked.length ? 'Install and finish' : 'Finish without software', off: pending === 'install', go: () => install(picked) }
    : at === 'installing' && stopped ? { label: 'Try again', off: pending === 'install', go: () => install(items.map((i) => i.id).filter((id) => !basics.includes(id))) }
    : undefined;
  const back = confirm ? { label: 'Back', go: reset }
    : at === 'changed' ? { label: 'Use another address', go: reset }
    : at === 'connecting' ? { label: 'Stop', go: reset }
    : at === 'address' && leave ? { label: 'Cancel', go: leave }
    : at === 'preparing' && stopped && onLeave ? { label: 'Cancel', go: () => { reset(); onLeave(); } }
    : at === 'installing' && stopped ? { label: 'Finish without it', go: () => setSkipped(true) }
    : undefined;

  const lead = at === 'done' ? 'Close its lid, on the charger. It starts taking jobs.'
    : stopped ? ''
    : at === 'preparing' ? 'Keep its lid open and leave it on the charger.'
    : at === 'installing' ? 'Large downloads can take a while. You can close this window.'
    : '';

  return (
    <main className="setup">
      <div className="setup-n">Add a Mac, step {n} of 4</div>
      <div className="setup-body">
        <div className="setup-title">
          {at === 'done' && <Octo size={84} />}
          <h1 ref={heading} tabIndex={-1}>{title}</h1>
        </div>
        {lead && <p className="setup-lead">{lead}</p>}
        {box && (
          <div className="setup-error" role="alert">
            <div>{box.title}</div>
            <div>{box.text}</div>
          </div>
        )}
        {addressStep && (
          <>
            <div className="setup-box">
              <div>First, on that Mac, with its owner’s permission</div>
              <ol>
                <li>Create an administrator user just for jobs, in Users &amp; Groups.</li>
                <li>Turn on Remote Login for that user, in General, Sharing.</li>
                <li>Leave it on the charger with the lid open.</li>
              </ol>
            </div>
            <Field
              id="s-addr" label="Address" value={address} disabled={at === 'connecting'} enter={connect}
              change={(v) => { setAddress(v); setError(undefined); }}
              bad={code === 'badaddress'}
              hint={code === 'badaddress' ? 'Write it as user@mac.local' : 'The user you created, then the address shown under Remote Login'}
            />
            <Field
              id="s-alias" label="Name it" value={alias} disabled={at === 'connecting'} enter={connect}
              change={(v) => { setAlias(v); setError(undefined); }}
              bad={code === 'taken' || code === 'badname'}
              hint={code === 'taken' ? `You already have a Mac called ${alias}` : code === 'badname' ? 'Use lowercase letters, digits, - and _' : 'How you and Claude will refer to it'}
            />
          </>
        )}
        {confirm && (
          <>
            <div className="setup-box key">
              <div>{host} answered {setup!.known ? 'with the key you already trust' : 'for the first time'}</div>
              <div className="mono">{setup!.fingerprint}</div>
            </div>
            <Field
              id="s-pw" label={`Password of the user ${user}`} value={password} password
              change={(v) => { setPassword(v); setError(undefined); }} enter={() => password && prepare(password)}
              hint="Used now and never saved. After this, only the key on your Mac opens that user over SSH."
            />
            <div className="setup-changes">
              <div>What will change on that Mac</div>
              <ul>
                <li>Password login over SSH turns off for the user {user} only.</li>
                <li>The guard is installed. It stops everything when the lid opens.</li>
              </ul>
            </div>
          </>
        )}
        {at === 'software' && (
          <>
            <p className="c-mute">Each one is an extension. You can add or change them later.</p>
            <div className="soft">
              {offered.map((o) => {
                const on = checked(o.name, o.on);
                return (
                  <div className={on ? 'on' : undefined} key={o.name}>
                    <input type="checkbox" id={`soft-${o.name}`} checked={on} onChange={() => setPicks({ ...picks, [o.name]: !on })} />
                    <label htmlFor={`soft-${o.name}`}>
                      <span>{o.title}</span>
                      <span>{o.description}</span>
                    </label>
                  </div>
                );
              })}
            </div>
          </>
        )}
        {rows && <Steps rows={rows} />}
        {at === 'done' && <p className="c-mute">Maintenance is on for 1 hour, so you can still use it with the lid open.</p>}
      </div>
      <div className="setup-foot">
        {back && <button type="button" className="btn" onClick={back.go}>{back.label}</button>}
        {next && <button type="button" className="btn pri" disabled={next.off} onClick={next.go}>{next.label}</button>}
        {at === 'done' && (
          <>
            <button type="button" className="btn" onClick={() => finish('claude')}>Connect Claude Desktop</button>
            <button type="button" className="btn pri" onClick={() => finish('mac')}>Done</button>
          </>
        )}
      </div>
    </main>
  );
}
