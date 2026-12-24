import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { Popover } from './popover/Popover';
import { useAppState } from './shared/useAppState';
import './shared/theme.css';
import './popover/popover.css';

function App() {
  const state = useAppState();
  return state ? <Popover state={state} /> : null;
}

createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>);
