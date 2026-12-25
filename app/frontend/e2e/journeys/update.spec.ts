// An update of the app that was undone: the release was handed to the
// installer once, and this version is the one running again.
import { expect, test } from '../fixtures';
import { Guard } from '../guardrails';

const words = 'The update did not finish. You still have 0.5.0.';

test.describe('J26 an update that was undone', () => {
  // The dev server is version 0.5.0 and finds release 0.5.1.
  test.use({ appFile: { autoUpdate: true, openAtLogin: false, notify: true, tried: '0.5.1' } });

  test('Settings and the popover say so, and "Try again" starts it again', async ({ win, page, popover: p, shot }) => {
    const guard = new Guard();
    await win.open();
    await win.openTab('Settings');
    await p.open();
    await expect(win.text(words)).toBeVisible();
    await expect(p.text(words)).toBeVisible();
    await shot('1-settings');
    await shot('2-popover', p.page);
    await guard.check(p.page, 'popover, update undone');
    await guard.check(page, 'settings, update undone');
    await page.setViewportSize({ width: 820, height: 560 });
    await guard.check(page, 'settings, update undone');

    let sent = page.waitForRequest((r) => r.url().endsWith('/api/installUpdate'));
    await win.press('Try again');
    await sent;
    await expect(win.text('Downloading and verifying 0.5.1. The app restarts by itself.')).toBeVisible();
    await expect(p.text('Downloading version 0.5.1. The app restarts by itself.')).toBeVisible();
    await shot('3-trying-again');

    // The stand-in replaces nothing, so 5 s later it reads as undone again.
    await expect(p.text(words)).toBeVisible({ timeout: 30_000 });
    sent = p.page.waitForRequest((r) => r.url().endsWith('/api/installUpdate'));
    await p.press('Try again');
    await sent;
    await expect(p.text('Downloading version 0.5.1. The app restarts by itself.')).toBeVisible();
    expect(guard.found, guard.found.join('\n')).toEqual([]);
  });
});
