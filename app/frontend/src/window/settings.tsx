import type { ReactNode } from 'react';
import type { Mac, State } from '../api';
import { when } from '../shared/format';

interface Line {
  title: string;
  text: string;
  warn?: boolean;
  label?: string;
  /** Without it the button is shown busy. */
  go?: () => void;
}

interface Props {
  state: State;
  mac: Mac;
  checkApp: () => void;
  installApp: () => void;
  updateMac: () => void;
  set: (s: { autoUpdate?: boolean; openAtLogin?: boolean; notify?: boolean }) => void;
  openNotifications: () => void;
  remove: () => void;
}

function appLine({ state, checkApp, installApp }: Props): Line {
  const { version, update } = state.app;
  const title = `tentacles ${version} on your Mac`;
  switch (update.state) {
    case 'current': return { title, text: update.checkedAt ? `Up to date. Checked ${when(update.checkedAt, state.now)}` : 'Up to date.', label: 'Check now', go: checkApp };
    case 'checking': return { title, text: 'Checking for updates', label: 'Check now' };
    case 'new': return { title, text: `Version ${update.latest} is out`, label: 'Update', go: installApp };
    case 'downloading': return { title, text: `Downloading and verifying ${update.latest}. The app restarts by itself.`, label: 'Update' };
    case 'updated': return { title, text: 'Updated just now', label: 'Check now', go: checkApp };
    case 'failed': return {
      title, warn: true, label: 'Try again', go: update.latest ? installApp : checkApp,
      text: update.error === 'signature' ? `Version ${update.latest} did not pass the signature check. You still have ${version}.`
        : update.error === 'network' ? 'Your Mac is off the network.'
        : `The update did not finish. You still have ${version}.`,
    };
  }
}

function macLine({ state, mac, updateMac }: Props): Line {
  const title = mac.version ? `tentacles ${mac.version} on ${mac.alias}` : `tentacles on ${mac.alias}`;
  const label = `Update ${mac.alias}`;
  switch (mac.versionState) {
    case 'old': return { title, text: 'Older than this app. Asks for the password of that Mac', label, go: updateMac };
    case 'updating': return { title, text: `Installing ${state.app.version}. The guard restarts in maintenance.`, label };
    case 'current': return { title, text: 'Same version as this app' };
    case 'failed': return { title, text: 'The update stopped halfway. The old guard is still watching.', warn: true, label: 'Try again', go: updateMac };
    case 'unknown': return { title: `tentacles on ${mac.alias}`, text: 'The version shows up when that Mac answers' };
  }
}

function Row({ title, text, warn, children }: { title: string; text: string; warn?: boolean; children?: ReactNode }) {
  return (
    <div className="set-row">
      <div>
        <div>{title}</div>
        <div><span className={warn ? 'c-warn' : undefined}>{text}</span></div>
      </div>
      {children}
    </div>
  );
}

const Update = ({ line }: { line: Line }) => (
  <Row title={line.title} text={line.text} warn={line.warn}>
    {line.label && <button type="button" className="btn" disabled={!line.go} onClick={line.go}>{line.label}</button>}
  </Row>
);

const Switch = ({ label, on, flip }: { label: string; on: boolean; flip: () => void }) => (
  <button type="button" className="switch" role="switch" aria-checked={on} aria-label={label} onClick={flip}><span /></button>
);

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h2>{title}</h2>
      {children}
    </section>
  );
}

export function Settings(props: Props) {
  const { state, mac, set, openNotifications, remove } = props;
  const { autoUpdate, openAtLogin, notify, notifyBlocked } = state.app.settings;
  return (
    <div className="settings">
      <Group title="Updates">
        <Update line={appLine(props)} />
        <Update line={macLine(props)} />
        <Row title="Install app updates automatically" text="Restarts the app when no window is open">
          <Switch label="Install app updates automatically" on={autoUpdate} flip={() => set({ autoUpdate: !autoUpdate })} />
        </Row>
      </Group>
      <Group title="Your Mac">
        <Row title="Open at login" text="Shows the octopus in the menu bar">
          <Switch label="Open at login" on={openAtLogin} flip={() => set({ openAtLogin: !openAtLogin })} />
        </Row>
        <Row title="Tell me when a job ends" text={notifyBlocked ? 'macOS is blocking notifications. Allow them in System Settings.' : 'Also when an open lid stops it'}>
          <Switch label="Tell me when a job ends" on={notify && !notifyBlocked} flip={() => (notifyBlocked ? openNotifications() : set({ notify: !notify }))} />
        </Row>
      </Group>
      <Group title={mac.alias}>
        <Row title="Address" text={`${mac.user}@${mac.address}`} />
        <Row title="Remove from the list" text="Nothing is deleted on that Mac">
          <button type="button" className="btn" onClick={remove}>Remove</button>
        </Row>
      </Group>
    </div>
  );
}
