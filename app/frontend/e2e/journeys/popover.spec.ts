import { expect, test } from '../fixtures';

test.describe('J1 popover', () => {
  test('open another Mac, pause it, end maintenance, and ask first with the lid open', async ({ popover: p, stack, shot }) => {
    await p.open();
    await expect(p.summary('1 of 3 Macs working')).toBeVisible();
    await expect(p.mac('office')).toHaveAttribute('aria-expanded', 'true');
    await shot('1-open', p.page);

    await p.pick('studio');
    await expect(p.mac('studio')).toHaveAttribute('aria-expanded', 'true');
    await expect(p.mac('office')).toHaveAttribute('aria-expanded', 'false');
    await shot('2-other-mac', p.page);

    // Lid closed: maintenance starts and ends without a question.
    await p.pick('office');
    await p.press('Pause for 1 hour');
    await expect(p.mac('office')).toHaveAccessibleName(/^office Guard paused until \d\d:\d\d maintenance$/);
    await expect(p.summary('0 of 3 Macs working')).toBeVisible();
    expect(stack.fakeMac('office-mac.local').report.status.mode).toBe('maintenance');
    await shot('3-paused', p.page);
    await p.press('End maintenance');
    await expect(p.mac('office')).toHaveAccessibleName(/ working$/);
    expect(stack.fakeMac('office-mac.local').report.status.mode).toBe('working');

    // Lid open: it asks, and "Not now" changes nothing.
    await p.pick('studio');
    await p.press('Pause for 1 hour');
    await expect(p.mac('studio')).toHaveAccessibleName(/^studio Lid open, paused until \d\d:\d\d maintenance$/);
    await p.press('End maintenance');
    await expect(p.text(/Ending maintenance closes the session of the user jobs there/)).toBeVisible();
    await shot('4-asks-first', p.page);
    await p.press('Not now');
    await expect(p.button('End it')).toHaveCount(0);
    await expect(p.mac('studio')).toHaveAccessibleName(/ maintenance$/);
    expect(stack.fakeMac('studio-mac.local').report.status.mode).toBe('maintenance');

    await p.press('End maintenance');
    await p.press('End it');
    await expect(p.mac('studio')).toHaveAccessibleName(/^studio Lid open, in use by its owner stopped$/);
    expect(stack.fakeMac('studio-mac.local').report.status.mode).toBe('stopped');
    await shot('5-ended', p.page);
  });
});
