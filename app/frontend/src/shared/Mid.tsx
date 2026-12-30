import { useLayoutEffect, useRef, useState } from 'react';

/** Text on one line, cut in the middle when it does not fit: the end of a
 *  command or an image says as much as its start. All of it stays readable by
 *  VoiceOver, and shows on hover, as `title` when there is more to say. */
export function Mid({ text, mono, title }: { text: string; mono?: boolean; title?: string }) {
  const box = useRef<HTMLSpanElement>(null);
  const [cut, setCut] = useState<string>();

  useLayoutEffect(() => {
    const el = box.current!;
    const fit = () => {
      const shown = el.querySelector<HTMLElement>('[data-shown]')!;
      const before = shown.textContent;
      const fits = (s: string) => {
        shown.textContent = s;
        return shown.offsetWidth <= el.clientWidth;
      };
      let next: string | undefined;
      if (!fits(text)) {
        const cutTo = (n: number) => {
          const tail = Math.floor(n * 0.42);
          return `${text.slice(0, n - tail).trimEnd()}…${text.slice(text.length - tail).trimStart()}`;
        };
        let lo = 2;
        let hi = text.length - 1;
        while (lo < hi) {
          const n = Math.ceil((lo + hi) / 2);
          if (fits(cutTo(n))) lo = n;
          else hi = n - 1;
        }
        next = cutTo(lo);
      }
      // React owns this text: put back what it wrote.
      shown.textContent = before;
      setCut(next);
    };
    fit();
    if (typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(fit);
    watch.observe(el);
    let gone = false;
    void document.fonts?.ready.then(() => { if (!gone) fit(); });
    return () => { gone = true; watch.disconnect(); };
  }, [text]);

  return (
    <span className={mono ? 'mid mono' : 'mid'} ref={box} title={title ?? (cut && text)}>
      <span data-shown aria-hidden={cut ? true : undefined}>{cut ?? text}</span>
      {cut && <span className="vh">{text}</span>}
    </span>
  );
}
