import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { useAppState } from './shared/useAppState';
import { Window } from './window/Window';
import './shared/theme.css';
import './window/window.css';
import './setup/setup.css';

function App() {
  const state = useAppState();
  return state ? <Window state={state} /> : null;
}

createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>);
