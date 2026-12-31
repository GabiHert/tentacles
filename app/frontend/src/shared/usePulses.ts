// While a job runs, a light goes from the head along its arm. Only transforms
// move, so nothing is drawn again and it costs next to nothing.
import { useEffect, useReducer, useRef, type RefObject } from 'react';

const LENGTH = 14;
const SPEED = 50; // px a second
const calm = () => typeof matchMedia === 'undefined' || matchMedia('(prefers-reduced-motion: reduce)').matches;

/** `size` is the head, `y` the middle of a row's first line. */
export function usePulses(box: RefObject<HTMLElement>, size: number, y: number) {
  const [, again] = useReducer((n: number) => n + 1, 0);
  const running = useRef(new Map<Element, { path: string; stop: () => void }>());

  useEffect(() => {
    const el = box.current;
    if (!el || typeof matchMedia === 'undefined') return;
    const motion = matchMedia('(prefers-reduced-motion: reduce)');
    motion.addEventListener('change', again);
    // Rows get taller or shorter when a question opens or text wraps.
    const watch = new ResizeObserver(again);
    watch.observe(el);
    return () => { motion.removeEventListener('change', again); watch.disconnect(); };
  }, [box]);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const rows = el.querySelectorAll<HTMLElement>('li.row');
    const here = new Set<Element>();
    for (const pulse of el.querySelectorAll<HTMLElement>('.pulse')) {
      const [down, across] = pulse.querySelectorAll<HTMLElement>('.lane') as unknown as [HTMLElement, HTMLElement];
      const row = rows[Number(pulse.dataset.row)];
      if (!row || calm() || !pulse.animate) continue;
      const left = Number(pulse.dataset.from);
      const middle = row.getBoundingClientRect().top - el.getBoundingClientRect().top + y;
      const drop = middle - 7 - size;
      const reach = Number(pulse.dataset.to) - left - 7;
      if (drop <= 0) continue;
      here.add(pulse);
      const path = [left, middle, reach].map(Math.round).join();
      const old = running.current.get(pulse);
      if (old?.path === path) continue;
      old?.stop();
      Object.assign(down.style, { left: `${left}px`, top: `${size}px`, height: `${drop}px` });
      Object.assign(across.style, { left: `${left + 7}px`, top: `${middle}px`, width: `${reach}px` });
      const all = drop + reach + 2 * LENGTH + 60; // with a rest before the next one
      const turn = (drop + LENGTH) / all;
      const end = turn + (reach + LENGTH) / all;
      // Arms side by side do not pulse in step.
      const time = { duration: (all / SPEED) * 1000, iterations: Infinity, delay: -Number(pulse.dataset.row) * 700 };
      const one = down.firstElementChild!.animate([{ transform: `translateY(${-LENGTH}px)` }, { transform: `translateY(${drop}px)`, offset: turn }, { transform: `translateY(${drop}px)` }], time);
      const two = across.firstElementChild!.animate([
        { transform: `translateX(${-LENGTH}px)` }, { transform: `translateX(${-LENGTH}px)`, offset: turn },
        { transform: `translateX(${reach}px)`, offset: end }, { transform: `translateX(${reach}px)` },
      ], time);
      running.current.set(pulse, { path, stop: () => { one.cancel(); two.cancel(); } });
    }
    for (const [pulse, { stop }] of running.current) {
      if (here.has(pulse)) continue;
      stop();
      running.current.delete(pulse);
    }
  });
}
