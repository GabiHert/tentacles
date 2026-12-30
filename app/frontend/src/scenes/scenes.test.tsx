// words.json holds what every scene says, so no word changes unnoticed. After a
// change that is meant, write it again and read the difference:
//
//   UPDATE_WORDS=1 npx vitest run src/scenes/scenes.test.tsx
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import axe from 'axe-core';
import { act, render } from '@testing-library/react';
import { afterAll, describe, expect, it } from 'vitest';
import { additions, scenes } from './scenes';

const file = join(import.meta.dirname, 'words.json');
const update = !!process.env.UPDATE_WORDS;
const all = [...scenes, ...additions];
const written: Record<string, string> = {};
const kept = (): Record<string, string> => JSON.parse(readFileSync(file, 'utf8'));

/** What a scene shows and what it tells a screen reader, in document order:
 *  text, then [accessible name], {title} and =what a field holds. */
function words(root: Element): string {
  let out = '';
  const walk = (n: Node) => {
    if (n.nodeType === 3) return void (out += (n as Text).data);
    if (!(n instanceof Element)) return;
    out += ' ';
    const label = n.getAttribute('aria-label');
    const title = n.getAttribute('title');
    if (label) out += `[${label}] `;
    if (title) out += `{${title}} `;
    if (n instanceof HTMLInputElement && n.type !== 'checkbox' && n.value) out += `=${n.value} `;
    n.childNodes.forEach(walk);
    out += ' ';
  };
  walk(root);
  return out.replace(/\s+/g, ' ').trim();
}

describe('the words of every scene', () => {
  afterAll(() => {
    if (update) writeFileSync(file, JSON.stringify(written, null, 1) + '\n');
  });

  it.skipIf(update)('are kept for each scene, and for no other', () => {
    expect(Object.keys(kept())).toEqual(all.map((s) => s.name));
  });

  it.each(all)('$name says what it said', async (scene) => {
    const { container } = render(scene.render());
    await act(async () => {});
    written[scene.name] = words(container);
    if (!update) expect(written[scene.name]).toBe(kept()[scene.name]);
  });
});

describe('accessibility', () => {
  it.each(all)('axe finds nothing serious in $name', async (scene) => {
    const { container } = render(scene.render());
    await act(async () => {});
    const found = await axe.run(container, { rules: { 'color-contrast': { enabled: false } } });
    expect(found.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html}`)).toEqual([]);
  });
});
