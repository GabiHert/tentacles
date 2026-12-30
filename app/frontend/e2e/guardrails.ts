// What every screen owes, in light and in dark: no broken value on it, nothing
// serious axe finds (color contrast included, which a real browser can
// measure) and nothing that scrolls or sticks out sideways. Findings are
// collected, so one run lists all of them.
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import type { Page } from '@playwright/test';

const axe = readFileSync(createRequire(import.meta.url).resolve('axe-core/axe.min.js'), 'utf8');

export class Guard {
  readonly found: string[] = [];
  /** axe findings below serious: the project's rule lets them pass. */
  readonly notes: string[] = [];
  readonly seen: string[] = [];

  async check(page: Page, screen: string) {
    for (const scheme of ['light', 'dark'] as const) await this.checkIn(page, screen, scheme);
    await page.emulateMedia({ colorScheme: null, reducedMotion: null });
  }

  private async checkIn(page: Page, screen: string, scheme: 'light' | 'dark') {
    const size = page.viewportSize()!;
    const at = `${screen} at ${size.width}x${size.height} ${scheme}`;
    this.seen.push(at);
    // Entry animations would be measured half faded.
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    const shown = await page.evaluate(() =>
      [document.body.innerText, ...[...document.querySelectorAll('input')].map((i) => i.value)].join('\n'));
    const broken = shown.match(/.*(\bundefined\b|\bNaN\b|\[object Object\]|Invalid Date).*/);
    if (broken) this.found.push(`${at}: broken text "${broken[0]}"`);

    if (!(await page.evaluate(() => 'axe' in window))) await page.evaluate(axe);
    const violations = await page.evaluate(async () => {
      const result = await (window as any).axe.run(document, { rules: { 'color-contrast': { enabled: true } } });
      return result.violations.map((v: any) => ({
        serious: v.impact === 'serious' || v.impact === 'critical',
        text: `${v.id} (${v.impact}) ${v.nodes.slice(0, 3).map((n: any) => `${n.target.join(' ')}: ${(n.any[0]?.message ?? n.failureSummary).replace(/\s+/g, ' ')}`).join('; ')}${v.nodes.length > 3 ? ` and ${v.nodes.length - 3} more` : ''}`,
      }));
    });
    for (const v of violations) (v.serious ? this.found : this.notes).push(`${at}: ${v.text}`);

    const sideways = await page.evaluate(() => {
      const out: string[] = [];
      const name = (e: Element) => `${e.tagName.toLowerCase()}.${e.getAttribute('class') ?? ''} "${(e.textContent ?? '').slice(0, 40)}"`;
      const page = document.documentElement;
      if (page.scrollWidth > page.clientWidth) out.push(`the page scrolls ${page.scrollWidth - page.clientWidth}px sideways`);
      for (const e of document.querySelectorAll('body *')) {
        const style = getComputedStyle(e);
        if (/auto|scroll/.test(style.overflowX) && e.scrollWidth > e.clientWidth + 1) out.push(`${name(e)} scrolls sideways`);
        if (e.matches('button, input') && !e.closest('.vh') && e.getBoundingClientRect().right > innerWidth + 1) out.push(`${name(e)} sticks out on the right`);
      }
      return out;
    });
    for (const s of sideways) this.found.push(`${at}: ${s}`);
  }
}
