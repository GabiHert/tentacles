// Every board of the design has a scene, with the same words in the same order.
import axe from 'axe-core';
import { act, render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import designText from './design-text.json';
import { additions, scenes } from './scenes';

/** Text and accessible names in document order, as scripts/design-text.mjs reads them. */
function words(root: Element): string {
  const parts: string[] = [];
  const walk = (n: Node) => {
    if (n.nodeType === 3) return void parts.push((n as Text).data);
    if (!(n instanceof Element)) return;
    const label = n.getAttribute('aria-label');
    // A button with words may carry a longer name, which the design does not draw.
    if (label && !(n instanceof HTMLButtonElement && n.textContent?.trim())) parts.push(label);
    if (n instanceof HTMLInputElement && n.type !== 'checkbox') parts.push(n.value);
    n.childNodes.forEach(walk);
  };
  walk(root);
  return parts.join('').replace(/\s+/g, '');
}

describe('scenes', () => {
  it('cover every board', () => {
    expect(scenes.map((s) => s.name).sort()).toEqual(Object.keys(designText).sort());
  });

  it.each(scenes)('$name says what the design says', async (scene) => {
    const { container } = render(scene.render());
    await act(async () => {});
    expect(words(container)).toBe((designText as Record<string, string>)[scene.name]!.replace(/\s+/g, ''));
  });
});

describe('accessibility', () => {
  it.each([...scenes, ...additions])('axe finds nothing serious in $name', async (scene) => {
    const { container } = render(scene.render());
    await act(async () => {});
    const found = await axe.run(container, { rules: { 'color-contrast': { enabled: false } } });
    expect(found.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html}`)).toEqual([]);
  });
});
