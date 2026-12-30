import { expect, test } from '../fixtures';

test.describe('J7 keyboard only', () => {
  test('open New job, fill it, start it and close a dialog with Escape', async ({ win, page, stack, shot }) => {
    stack.jobsTake(120);
    await win.open();
    await expect(win.title('office')).toBeVisible();
    // Nothing is focused on opening.
    expect(await page.evaluate(() => document.activeElement === document.body)).toBe(true);

    // Disabled, and out of the Tab order, until the Mac has answered.
    await expect(win.button('New job')).toBeEnabled();
    await win.tabTo(win.button('New job'));
    await shot('1-focus-on-new-job');
    await page.keyboard.press('Enter');
    await expect(win.field('Project folder')).toBeFocused();

    // Escape closes and gives focus back.
    await page.keyboard.press('Escape');
    await expect(win.dialog()).toHaveCount(0);
    await expect(win.button('New job')).toBeFocused();

    await page.keyboard.press('Space');
    await expect(win.field('Project folder')).toBeFocused();
    await page.keyboard.type('~/Code/my-project');
    await page.keyboard.press('Tab');
    await expect(win.field('Command')).toBeFocused();
    await page.keyboard.type('npm test');
    await shot('2-filled');

    // The form is part of the page: Tab leaves it, and comes back round.
    await win.tabTo(win.button('Start job'));
    await page.keyboard.press('Tab');
    await expect(win.button('Cancel')).toBeFocused();
    await page.keyboard.press('Tab');
    expect(await win.dialog().evaluate((d) => d.contains(document.activeElement))).toBe(false);
    await win.tabTo(win.field('Command'));
    await page.keyboard.press('Enter');
    await expect(win.says('Job started on office')).toBeVisible();
    await expect(win.arm('npm test')).toContainText('Running for');
    await shot('3-started');

    await win.tabTo(win.button('Cancel'));
    expect(await win.seen(win.button('Cancel')), 'seen while it has the focus').toBe(true);
    await page.keyboard.press('Enter');
    await expect(win.dialog('Cancel this job?')).toBeVisible();
    await shot('4-dialog');
    await page.keyboard.press('Escape');
    await expect(win.dialog()).toHaveCount(0);
    await expect(win.button('Cancel')).toBeFocused();
    expect(stack.fakeMac('office-mac.local').report.jobs[0].state).toBe('running');
    await shot('5-focus-returned');
  });
});
