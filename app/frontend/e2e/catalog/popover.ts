// The popover, by role and accessible name. Only one card is open at a time,
// so what is in it needs no scoping.
import type { Page } from '@playwright/test';

export class PopoverScreen {
  constructor(readonly page: Page, private url: string) {}

  open = () => this.page.goto(`${this.url}/popover.html`);
  summary = (text: string) => this.page.getByText(text, { exact: true });
  /** The row of a Mac: its name, why, and the mode. */
  mac = (name: string) => this.page.getByRole('button', { name: new RegExp(`^${name} `) });
  pick = (name: string) => this.mac(name).click();
  button = (name: string) => this.page.getByRole('button', { name, exact: true });
  press = (name: string) => this.button(name).click();
  text = (text: string | RegExp) => this.page.getByText(text);
}
