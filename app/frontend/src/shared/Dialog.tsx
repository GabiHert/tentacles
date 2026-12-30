import { useEffect, useRef, type ReactNode } from 'react';

const reachable = 'button:not(:disabled), input:not(:disabled), [tabindex="0"]';

/** A modal box: holds focus, closes on Escape and gives focus back. `inline`
 *  is part of the page instead, and lets the focus go. */
export function Dialog({ title, onClose, inline, children }: { title: string; onClose: () => void; inline?: boolean; children: ReactNode }) {
  const box = useRef<HTMLElement>(null);
  const close = useRef(onClose);
  close.current = onClose;

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    const inside = () => [...box.current!.querySelectorAll<HTMLElement>(reachable)];
    (box.current!.querySelector<HTMLElement>('input:not([type="checkbox"])') ?? inside()[0])?.focus();
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        close.current();
      }
      if (e.key !== 'Tab' || inline) return;
      const all = inside();
      const first = all[0];
      const last = all[all.length - 1];
      const here = document.activeElement;
      const out = !box.current!.contains(here);
      if (e.shiftKey ? here === first || out : here === last || out) {
        e.preventDefault();
        (e.shiftKey ? last : first)?.focus();
      }
    };
    document.addEventListener('keydown', key);
    return () => {
      document.removeEventListener('keydown', key);
      if (before?.isConnected) before.focus();
    };
  }, []);

  const body = (
    <section className={inline ? 'dialog inline' : 'dialog'} role="dialog" aria-modal={inline ? undefined : true} aria-label={title} ref={box}>
      <h2>{title}</h2>
      {children}
    </section>
  );
  return inline ? body : <div className="veil">{body}</div>;
}
