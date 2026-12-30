import { expect, test } from '../fixtures';

test.describe('J1 popover', () => {
  test('open another Mac, pause it, end maintenance, and ask first with the lid open', async ({ popover: p, stack, shot }) => {
    p.followHeight();
    await p.open();
    await expect(p.title('office')).toBeVisible();
    await expect(p.text('Lid closed, on charger. Ready for a job.')).toBeVisible();
    await expect(p.mac('studio')).toContainText('Stopped');
    await expect(p.mac('bedroom')).toContainText('No answer');
    await expect(p.mac('office')).toHaveCount(0);
    await shot('1-open', p.page);

    await p.pick('studio');
    await expect(p.title('studio')).toBeVisible();
    await expect(p.text(/^Lid open\. Its owner may be using it\./)).toBeVisible();
    await expect(p.mac('office')).toContainText('Working');
    await shot('2-other-mac', p.page);

    // Lid closed: maintenance starts and ends without a question.
    await p.pick('office');
    await p.press('Pause for 1 hour');
    await expect(p.text(/^Maintenance$/)).toBeVisible();
    await expect(p.text(/^Guard paused until \d\d:\d\d\. /)).toBeVisible();
    expect(stack.fakeMac('office-mac.local').report.status.mode).toBe('maintenance');
    await shot('3-paused', p.page);
    await p.press('End maintenance');
    await expect(p.text('Lid closed, on charger. Ready for a job.')).toBeVisible();
    expect(stack.fakeMac('office-mac.local').report.status.mode).toBe('working');

    // Lid open: it asks, and "Not now" changes nothing.
    await p.pick('studio');
    await p.press('Pause for 1 hour');
    await expect(p.text(/^Lid open, paused until \d\d:\d\d\. /)).toBeVisible();
    await p.press('End maintenance');
    await expect(p.text(/Ending maintenance closes the session of the user jobs there/)).toBeVisible();
    await shot('4-asks-first', p.page);
    await p.press('Not now');
    await expect(p.button('End it')).toHaveCount(0);
    await expect(p.text(/^Lid open, paused until/)).toBeVisible();
    expect(stack.fakeMac('studio-mac.local').report.status.mode).toBe('maintenance');

    await p.press('End maintenance');
    await p.press('End it');
    await expect(p.text(/^Lid open\. Its owner may be using it\./)).toBeVisible();
    await expect(p.button('Pause for 1 hour')).toBeVisible();
    expect(stack.fakeMac('studio-mac.local').report.status.mode).toBe('stopped');
    await shot('5-ended', p.page);

    // It asks for no more than it may have.
    expect(p.heights.length).toBeGreaterThan(0);
    for (const height of p.heights) expect(height >= 200 && height <= 640, `asked for ${height}`).toBe(true);
  });
});
