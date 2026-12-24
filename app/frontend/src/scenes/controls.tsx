// The control states of the design, drawn with the app's own classes.
const heads = ['Normal', 'Pointer over', 'Pressed or chosen', 'Keyboard focus', 'Not available', 'Busy or invalid'];
const none = <div key="none"><br /></div>;

const button = (cls: string, label: string, off = false) => (
  <button type="button" className={`btn ${cls}`} disabled={off}>{label}</button>
);
const field = (cls: string, value = 'office', off = false) => (
  <input type="text" aria-label="Example" className={`field ${cls}`} value={value} readOnly disabled={off} />
);
const toggle = (on: boolean, cls = '', off = false) => (
  <button type="button" role="switch" aria-checked={on} aria-label="Example" className={`switch ${cls}`} disabled={off}><span /></button>
);
const row = (cls: string) => <button type="button" className={`sample-row ${cls}`}>studio</button>;

const rows: [string, JSX.Element[]][] = [
  ['Main action', [button('pri', 'Start job'), button('pri is-over', 'Start job'), button('pri is-down', 'Start job'), button('pri is-focus', 'Start job'), button('pri', 'Start job', true), button('pri', 'Copying', true)]],
  ['Other action', [button('', 'Check now'), button('is-over', 'Check now'), button('is-down', 'Check now'), button('is-focus', 'Check now'), button('', 'Check now', true), button('', 'Checking', true)]],
  ['Field', [field(''), field('is-over'), field(''), field('is-focus'), field('', 'office', true), field('bad', 'Office!')]],
  ['Switch', [toggle(true), toggle(true, 'is-over'), toggle(false), toggle(true, 'is-focus'), toggle(true, '', true), none]],
  ['Mac or job row', [row(''), row('is-over'), row('is-chosen'), row('is-focus'), row('is-off'), none]],
];

export function Controls() {
  return (
    <div className="controls">
      <h1>Controls</h1>
      <div className="controls-row controls-heads">
        <span />
        {heads.map((h) => <span key={h}>{h}</span>)}
      </div>
      {rows.map(([name, cells]) => (
        <div className="controls-row" key={name}>
          <span>{name}</span>
          {cells.map((c, i) => <div className="cell" key={i}>{c}</div>)}
        </div>
      ))}
    </div>
  );
}
