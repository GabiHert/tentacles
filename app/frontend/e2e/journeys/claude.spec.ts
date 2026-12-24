import { expect, test } from '../fixtures';

test.describe('J6 Claude', () => {
  test('connect, restart, test, disconnect, show the configuration, sign in', async ({ win, context, stack, shot }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write']);
    await win.open();
    await win.claudePage();
    const desktop = win.row('Claude Desktop');
    await expect(desktop).toContainText('Adds an MCP server to its configuration');
    await shot('1-off');

    await desktop.getByRole('button', { name: 'Connect', exact: true }).click();
    await expect(win.dialog('Connect Claude Desktop?')).toBeVisible();
    await win.answer('Connect');
    await expect(desktop).toContainText('Almost there');
    await shot('2-restart-needed');

    await win.press('Restart Claude');
    await expect(win.says('Claude Desktop can use your Macs')).toBeVisible();
    await expect(desktop).toContainText('Connected');
    await expect(win.nav().getByRole('button', { name: /^Claude and MCP/ })).toContainText(/connected to \d apps?/);
    await shot('3-connected');

    await desktop.getByRole('button', { name: 'Test' }).click();
    await expect(desktop).toContainText('Testing');
    await expect(win.says('The MCP server answered with 3 Macs')).toBeVisible();
    await shot('4-tested');

    await desktop.getByRole('button', { name: 'Disconnect' }).click();
    await expect(win.dialog('Disconnect Claude Desktop?')).toBeVisible();
    await win.answer('Disconnect');
    await expect(win.says('Disconnected. Restart Claude Desktop to finish.')).toBeVisible();
    await expect(desktop).toContainText('Adds an MCP server to its configuration');
    await shot('5-disconnected');

    await win.press('Show configuration');
    await expect(win.dialog('Connect another app')).toContainText('"mcpServers"');
    await win.answer('Copy');
    await expect(win.dialog().getByRole('button', { name: 'Copied' })).toBeVisible();
    await shot('6-configuration');
    await win.answer('Close');

    const office = win.row('office');
    await expect(office).toContainText('Installed, not signed in');
    await office.getByRole('button', { name: 'Sign in' }).click();
    await expect(win.dialog('Sign in on office')).toContainText('claude setup-token');
    await win.type('Token', 'two words');
    await win.answer('Sign in');
    await expect(win.dialog().getByRole('alert')).toHaveText('Claude refused that token. Create another one and paste it whole.');
    await win.type('Token', 'fake-token-for-a-demo-mac');
    await shot('7-sign-in');
    await win.answer('Sign in');
    await expect(win.says('Claude can now ask office')).toBeVisible();
    await expect(win.main().getByText('Signed in', { exact: true })).toBeVisible();
    expect(stack.fakeMac('office-mac.local').report.claude.signed_in).toBe(true);
    await shot('8-signed-in');
  });
});
