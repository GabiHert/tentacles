import { expect, test } from '../fixtures';

test.describe('J5 settings', () => {
  test('update a Mac, keep the switches, remove a Mac', async ({ win, stack, shot }) => {
    await win.open();
    await win.pickMac('studio');
    await win.openTab('Settings');
    await expect(win.text('tentacles 0.4.0 on studio')).toBeVisible();
    await expect(win.text('jobs@studio-mac.local')).toBeVisible();
    await shot('1-old-version');

    await win.press('Update studio');
    await expect(win.dialog('Password of the user jobs')).toContainText('update tentacles');
    await win.type('Password', 'jobs');
    await win.answer('Continue');
    await expect(win.dialog()).toHaveCount(0);
    await expect(win.text('tentacles 0.5.0 on studio')).toBeVisible({ timeout: 30_000 });
    await expect(win.text('Same version as this app')).toBeVisible();
    expect(stack.fakeMac('studio-mac.local').report.version).toBe('0.5.0');
    await shot('2-updated');

    const switches = ['Install app updates automatically', 'Open at login', 'Tell me when a job ends'];
    const before: string[] = [];
    for (const name of switches) before.push((await win.toggle(name).getAttribute('aria-checked'))!);
    for (const [i, name] of switches.entries()) {
      await win.toggle(name).click();
      await expect(win.toggle(name)).toHaveAttribute('aria-checked', String(before[i] !== 'true'));
    }
    await shot('3-switched');
    await win.reload();
    await win.openTab('Settings');
    for (const [i, name] of switches.entries()) {
      await expect(win.toggle(name)).toHaveAttribute('aria-checked', String(before[i] !== 'true'));
    }
    const saved = JSON.parse(stack.read('.config', 'tentacles', 'app.json'));
    expect([saved.autoUpdate, saved.openAtLogin, saved.notify]).toEqual(before.map((b) => b !== 'true'));
    await shot('4-kept-after-reload');

    await win.pickMac('bedroom');
    await win.press('Remove');
    await expect(win.dialog('Remove bedroom from the list?')).toBeVisible();
    await shot('5-remove-asks');
    await win.answer('Cancel');
    await expect(win.mac('bedroom')).toBeVisible();
    await win.press('Remove');
    await win.answer('Remove');
    await expect(win.mac('bedroom')).toHaveCount(0);
    expect(stack.read('.config', 'tentacles', 'macs.json')).not.toContain('bedroom');
    await win.reload();
    await expect(win.mac('office')).toBeVisible();
    await expect(win.mac('bedroom')).toHaveCount(0);
    await shot('6-removed');
  });
});
