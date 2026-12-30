import { expect, test } from '../fixtures';

test.describe('J3 add a Mac', () => {
  test('refusals first, then garage from password to the list', async ({ win, stack, shot }) => {
    await win.open();
    await win.addMac();
    await expect(win.heading('Reach the other Mac')).toBeVisible();
    await expect(win.button('Connect')).toBeDisabled();

    await win.type('Address', 'garage');
    await win.type('Name it', 'garage');
    await win.press('Connect');
    await expect(win.text('Write it as user@mac.local')).toBeVisible();
    await shot('1-bad-address');

    await win.fill('Address', 'jobs@garage-mac.local');
    await win.fill('Name it', 'office');
    await win.press('Connect');
    await expect(win.text('You already have a Mac called office')).toBeVisible();
    await shot('2-name-taken');

    await win.fill('Address', 'jobs@attic-mac.local');
    await win.fill('Name it', 'garage');
    await win.press('Connect');
    await expect(win.alert()).toContainText('attic-mac.local did not answer');
    await shot('3-no-answer');

    await win.fill('Address', 'jobs@garage-mac.local');
    await win.press('Connect');
    await expect(win.heading('Is this the right Mac?')).toBeVisible();
    await expect(win.text(/^SHA256:/)).toBeVisible();
    await expect(win.button('Trust and prepare')).toBeDisabled();

    await win.type('Password of the user jobs', 'not-it');
    await win.press('Trust and prepare');
    await expect(win.alert()).toContainText('That password was refused');
    await expect(win.field('Password of the user jobs')).toHaveValue('');
    expect(stack.fakeMac('garage-mac.local').let_in).toBe(false);
    await shot('4-wrong-password');

    await win.type('Password of the user jobs', 'jobs');
    await win.press('Trust and prepare');
    await expect(win.heading('Add software, if your jobs need it')).toBeVisible({ timeout: 30_000 });
    await expect(win.checkbox(/^OrbStack/)).toBeChecked();
    await expect(win.checkbox(/^Disk limit/)).toBeChecked();
    await expect(win.checkbox(/^Claude Code/)).not.toBeChecked();
    await shot('5-software');

    await win.press('Install and finish');
    await expect(win.heading('garage is ready')).toBeVisible({ timeout: 30_000 });
    await expect(win.steps().filter({ hasText: 'OrbStack works' })).toBeVisible();
    await expect(win.steps().filter({ hasText: 'Disk limit works' })).toBeVisible();
    await shot('6-done');

    await win.press('Done');
    await expect(win.mac('garage')).toBeVisible();
    await expect(win.title('garage')).toBeVisible();
    await expect(win.mac('garage')).toHaveAccessibleName(win.macIs('garage', 'Maintenance'));
    expect(stack.read('.config', 'tentacles', 'macs.json')).toContain('jobs@garage-mac.local');
    await shot('7-in-the-list');
    await win.reload();
    await expect(win.mac('garage')).toBeVisible();
    await win.pickMac('garage');
    await win.openTab('Settings');
    await expect(win.text('jobs@garage-mac.local', )).toBeVisible();
  });
});
