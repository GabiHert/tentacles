import { expect, test } from '../fixtures';

test.describe('J7 keyboard only', () => {
  test('open New job, fill it, start it and close a dialog with Escape', async ({ win, page, stack, shot }) => {
    stack.jobsTake(120);
    await win.open();
    await expect(win.heading('office')).toBeVisible();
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

    // Focus stays in the dialog.
    for (let i = 0; i < 6; i++) {
      await page.keyboard.press('Tab');
      expect(await win.dialog().evaluate((d) => d.contains(document.activeElement))).toBe(true);
    }
    await win.tabTo(win.field('Command'));
    await page.keyboard.press('Enter');
    await expect(win.says('Job started on office')).toBeVisible();
    await expect(win.text(/^my-project, Running for/)).toBeVisible();
    await shot('3-started');

    await win.tabTo(win.button('Cancel job'));
    await page.keyboard.press('Enter');
    await expect(win.dialog('Cancel this job?')).toBeVisible();
    await shot('4-dialog');
    await page.keyboard.press('Escape');
    await expect(win.dialog()).toHaveCount(0);
    await expect(win.button('Cancel job')).toBeFocused();
    expect(stack.fakeMac('office-mac.local').report.jobs[0].state).toBe('running');
    await shot('5-focus-returned');
  });
});
