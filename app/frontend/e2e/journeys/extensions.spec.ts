import { expect, test } from '../fixtures';

test.describe('J4 extensions', () => {
  test('check, install with a password, create one', async ({ win, stack, shot }) => {
    await win.open();
    await win.openTab('Extensions');
    const orbstack = win.row('OrbStack');
    await expect(orbstack).toContainText('Works');
    await orbstack.getByRole('button', { name: 'Check now' }).click();
    await expect(orbstack).toContainText('Works');
    await shot('1-checked');

    const disk = win.row('Disk limit');
    await disk.getByRole('button', { name: 'Install', exact: true }).click();
    await expect(win.dialog('Password of the user jobs')).toContainText('install Disk limit');
    await win.type('Password', 'not-it');
    await win.answer('Continue');
    await expect(win.dialog().getByRole('alert')).toHaveText('That password is not right for the user jobs.', { timeout: 30_000 });
    await expect(win.field('Password')).toHaveValue('');
    expect(stack.fakeMac('office-mac.local').report.extensions).toEqual(['orbstack']);
    await shot('2-wrong-password');

    await win.type('Password', 'jobs');
    await win.answer('Continue');
    await expect(win.dialog()).toHaveCount(0);
    await expect(disk).toContainText('Works', { timeout: 30_000 });
    expect(stack.fakeMac('office-mac.local').report.extensions).toContain('disk-limit');
    await shot('3-installed');

    await win.press('Create');
    await win.type('Name', 'My Node');
    await win.answer('Create');
    await expect(win.dialog().getByRole('alert')).toHaveText('Use lowercase letters, digits and dashes.');
    await shot('4-bad-name');

    await win.fill('Name', 'node');
    await win.answer('Create');
    await expect(win.says('Created node.sh. Edit it, then install it here.')).toBeVisible();
    await expect(win.row('node').getByRole('button', { name: 'Install', exact: true })).toBeEnabled();
    expect(stack.read('.config', 'tentacles', 'extensions', 'node.sh')).toContain('install()');
    await shot('5-created');
  });
});
