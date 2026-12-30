// The popover, by role and accessible name. One Mac is open, as an octopus with
// its jobs; the others are buttons under it, and the footer acts on the open one.
import type { Page } from '@playwright/test';
import { Rows } from './rows';

export class PopoverScreen extends Rows {
  /** The heights it asked the app for, in order. */
  readonly heights: number[] = [];

  constructor(page: Page, private url: string) {
    super(page);
    page.on('request', (r) => {
      if (r.url().endsWith('/api/popoverHeight')) this.heights.push(r.postDataJSON().height);
    });
  }

  open = () => this.page.goto(`${this.url}/popover.html`);
  /** Gives the page the height it asks for, as the app does. */
  followHeight() {
    this.page.on('request', (r) => {
      if (r.url().endsWith('/api/popoverHeight')) void this.page.setViewportSize({ width: 400, height: r.postDataJSON().height });
    });
  }

  /** One of the Macs under the open one: its name, then how it is. */
  mac = (name: string) => this.page.getByRole('button', { name: new RegExp(`^${name} ?[A-Z0-9]`) });
  pick = (name: string) => this.mac(name).click();
}
