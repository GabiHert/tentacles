import { useState } from 'react';
import type { Mac, State } from '../api';
import { look } from '../shared/modes';

type Button = { label: string; go?: () => void; name?: string };

interface App {
  name: string;
  text: string;
  warn?: boolean;
  label?: string;
  buttons: Button[];
}

/** Both apps may offer these, so their names say which. */
const rowName = (label: string, app: string) =>
  label === 'Connect' || label === 'Disconnect' ? `${label} ${app}` : label === 'Look again' ? `Look for ${app} again` : undefined;

/** How many of Claude's apps can use the Macs. */
export function linked({ claude }: State): string {
  const n = (claude.desktop === 'on' || claude.desktop === 'testing' ? 1 : 0) + (claude.code === 'on' ? 1 : 0);
  return n ? `connected to ${n} ${n > 1 ? 'apps' : 'app'}` : 'not connected';
}

export interface ClaudeActions {
  connect: () => void;
  disconnect: () => void;
  repair: () => void;
  /** Resolves when Claude Desktop has restarted. */
  restart: () => Promise<unknown>;
  /** Resolves when the test is over. */
  test: () => Promise<unknown>;
  showFile: () => void;
  connectCode: () => void;
  disconnectCode: () => void;
  lookAgain: () => void;
  other: () => void;
  signIn: (mac: string) => void;
  install: (mac: string) => void;
}

function desktop(state: State, a: ClaudeActions, testing: boolean, test: () => void, restart?: () => void): App {
  const name = 'Claude Desktop';
  const connect: Button = { label: 'Connect', go: a.connect };
  const disconnect: Button = { label: 'Disconnect', go: a.disconnect };
  switch (testing ? 'testing' : state.claude.desktop) {
    case 'off': return { name, text: 'Adds an MCP server to its configuration', buttons: [connect] };
    case 'restart': return { name, text: 'Restart Claude Desktop to finish. A chat that is answering stops.', warn: true, label: 'Almost there', buttons: [{ label: 'Restart Claude', go: restart }] };
    case 'on': return { name, text: 'It can use your Macs from any chat', label: 'Connected', buttons: [{ label: 'Test', go: test }, disconnect] };
    case 'testing': return { name, text: 'Starting the MCP server and asking for your Macs', label: 'Testing', buttons: [{ label: 'Test' }, { label: 'Disconnect' }] };
    case 'moved': return { name, text: 'It points to an older copy of tentacles that is gone', warn: true, label: 'Broken', buttons: [{ label: 'Repair', go: a.repair }] };
    case 'bad': return { name, text: 'Its configuration file has a syntax error, so nothing was changed. Fix the file, then connect.', warn: true, label: 'Not connected', buttons: [{ label: 'Show file', go: a.showFile }, { label: 'Try again', go: a.connect }] };
    case 'missing': return { name, text: 'Not installed on your Mac', buttons: [{ label: 'Look again', go: a.lookAgain }] };
  }
}

function code(state: State, a: ClaudeActions): App {
  const name = 'Claude Code';
  const skill = 'which tells it when a job is worth sending';
  switch (state.claude.code) {
    case 'on': return { name, text: `Uses a skill, ${skill}`, label: 'Connected', buttons: [{ label: 'Disconnect', go: a.disconnectCode }] };
    case 'off': return { name, text: `Installs a skill, ${skill}`, buttons: [{ label: 'Connect', go: a.connectCode }] };
    case 'missing': return { name, text: 'Not installed on your Mac', buttons: [{ label: 'Look again', go: a.lookAgain }] };
  }
}

function there(mac: Mac, now: string, a: ClaudeActions): { text: string; button?: Button } {
  const { claudeInstalled: has, claudeSignedIn: signed } = mac;
  if (!look(mac, { now }).live) return { text: 'Shows up when that Mac answers' };
  if (!has) return { text: signed ? 'Signed in, but Claude Code is not working there' : 'Claude Code is not installed there', button: { label: 'Install', name: `Install Claude Code on ${mac.alias}`, go: () => a.install(mac.alias) } };
  if (signed) return { text: 'Signed in' };
  return { text: 'Installed, not signed in', button: { label: 'Sign in', name: `Sign in on ${mac.alias}`, go: () => a.signIn(mac.alias) } };
}

export function ClaudePage({ state, actions }: { state: State; actions: ClaudeActions }) {
  const [testing, setTesting] = useState(false);
  const test = () => {
    setTesting(true);
    void actions.test().finally(() => setTesting(false));
  };
  const [restarting, setRestarting] = useState(false);
  const restart = () => {
    setRestarting(true);
    void actions.restart().finally(() => setRestarting(false));
  };
  const apps: App[] = [
    desktop(state, actions, testing, test, restarting ? undefined : restart),
    code(state, actions),
    { name: 'Another app', text: 'Any app that supports MCP servers on your Mac', buttons: [{ label: 'Show configuration', go: actions.other }] },
  ];
  return (
    <div className="claude">
      <h1>Claude and MCP</h1>
      <p>Let Claude send jobs to your Macs. Desktop and other apps connect through the MCP server that comes with tentacles. It runs on your Mac, only while they use it.</p>
      <div>
        <section>
          <h2>Apps on your Mac</h2>
          <div className="card">
            {apps.map((app) => (
              <div className="app-row" key={app.name}>
                <div>
                  <div>{app.name}</div>
                  <div className={app.warn ? 'c-amber' : 'c-mute'}>{app.text}</div>
                </div>
                <span className={app.warn ? 'c-amber' : 'c-ink'}>{app.label}</span>
                {app.buttons.map((b) => (
                  <button type="button" className="btn" key={b.label} disabled={!b.go} onClick={b.go} aria-label={rowName(b.label, app.name)}>{b.label}</button>
                ))}
              </div>
            ))}
          </div>
        </section>
        <section>
          <h2>Claude Code on your Macs</h2>
          <p>Sign in on a Mac so Claude can ask what is going on there, such as what fills its disk.</p>
          <div className="card">
            {state.macs.map((mac) => {
              const row = there(mac, state.now, actions);
              return (
                <div className="mac-row" key={mac.alias}>
                  <div>
                    <div>{mac.alias}</div>
                    <div>{row.text}</div>
                  </div>
                  {row.button && <button type="button" className="btn" aria-label={row.button.name} onClick={row.button.go}>{row.button.label}</button>}
                </div>
              );
            })}
          </div>
        </section>
        <div className="limits">
          <section className="card">
            <h2>Claude can</h2>
            <ul>
              <li>See your Macs and whether they can work</li>
              <li>Start, follow and cancel jobs</li>
              <li>Bring results back into your project</li>
              <li>Check that extensions work</li>
            </ul>
          </section>
          <section className="card">
            <h2>Only you can</h2>
            <ul>
              <li>Pause or resume the guard</li>
              <li>Add or update a Mac</li>
              <li>Install software there</li>
              <li>Clean jobs and project copies</li>
            </ul>
          </section>
        </div>
      </div>
    </div>
  );
}
