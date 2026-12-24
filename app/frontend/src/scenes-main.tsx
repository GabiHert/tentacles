// One scene by name, for compare.mjs. Not part of the app's bundle.
import { createRoot } from 'react-dom/client';
import { additions, scenes } from './scenes/scenes';
import './shared/theme.css';
import './popover/popover.css';
import './window/window.css';
import './setup/setup.css';
import './scenes/controls.css';

const name = new URLSearchParams(location.search).get('name');
createRoot(document.getElementById('root')!).render([...scenes, ...additions].find((s) => s.name === name)?.render() ?? <p>No such scene</p>);
setTimeout(async () => {
  await document.fonts.ready;
  // A dialog takes the focus; the boards are drawn without it.
  (document.activeElement as HTMLElement | null)?.blur();
  setTimeout(() => ((window as unknown as { ready: boolean }).ready = true), 50);
}, 50);
