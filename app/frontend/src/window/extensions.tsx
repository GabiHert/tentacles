import { useEffect } from 'react';
import type { Extension, Mac } from '../api';
import { useCall } from '../shared/context';
import { errorText } from '../shared/errors';
import { stripAnsi } from '../shared/format';
import { look } from '../shared/modes';
import { Nothing } from './jobs';

export const extensionTitle = (mac: Mac | undefined, name: string) => mac?.extensions.find((e) => e.name === name)?.title ?? name;

const how: Record<Extension['state'], { label: string; color: string; action: string; busy?: boolean }> = {
  unknown: { label: 'Not checked yet', color: 'c-mute', action: 'Check now' },
  ok: { label: 'Works', color: 'c-ink', action: 'Check now' },
  fails: { label: 'Check fails', color: 'c-amber', action: 'Install again' },
  none: { label: '', color: 'c-mute', action: 'Install' },
  checking: { label: 'Checking', color: 'c-mute', action: 'Check now', busy: true },
  installing: { label: 'Installing', color: 'c-coral', action: 'Install', busy: true },
};

interface Props {
  mac: Mac;
  now: string;
  install: (name: string) => void;
  create: () => void;
  toast: (text: string) => void;
}

export function Extensions({ mac, now, install, create, toast }: Props) {
  const call = useCall();
  const { live, runs } = look(mac, { now });
  const check = (name?: string) =>
    call('checkExtensions', { mac: mac.alias, name }).catch((e) => toast(errorText(e, { mac: mac.alias, user: mac.user })));

  // What works is only known after asking, so ask when the tab opens.
  useEffect(() => {
    if (runs) void check();
  }, [mac.alias, runs]);

  return (
    <div className="exts">
      <p>Software added to this Mac for your jobs. Each extension knows how to install itself and how to check that it works.</p>
      {!live && <Nothing title="Nothing to show yet" text={`Extensions show up when ${mac.alias} answers.`} />}
      {live && mac.extensions.map((e) => {
        const h = how[e.state];
        const log = e.state === 'installing' ? e.log || `Installing ${e.title}` : e.state === 'fails' ? e.log : '';
        return (
          <section className="card ext" key={e.name}>
            <div className="ext-row">
              <div>
                <h3>{e.title}</h3>
                <div>{e.description}</div>
              </div>
              <div className={`ext-state ${h.color}`}>{h.label}</div>
              <button type="button" className="btn" disabled={h.busy || !runs} onClick={() => (h.action === 'Check now' ? void check(e.name) : install(e.name))}>
                {h.action}
              </button>
            </div>
            {log && <div className="log">{stripAnsi(log)}</div>}
          </section>
        );
      })}
      {live && (
        <section className="ext-own">
          <div>
            <h3>Your own</h3>
            <div>A script with a check and an install</div>
          </div>
          <button type="button" className="btn" onClick={create}>Create</button>
        </section>
      )}
    </div>
  );
}
