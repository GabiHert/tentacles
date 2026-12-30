// A Mac and its jobs, drawn the same way in the popover and on the Overview: a
// list named "Jobs on <mac>", with a row for each job. The row's command
// chooses it; "Output" and "Cancel" show on hover, focus or choice.
import type { Locator, Page } from '@playwright/test';

export class Rows {
  constructor(readonly page: Page) {}

  /** The list of a Mac's jobs. */
  jobs = (mac = 'office') => this.page.getByRole('list', { name: `Jobs on ${mac}` });
  arms = (mac = 'office') => this.jobs(mac).getByRole('listitem');
  command = (command: string) => this.page.getByRole('button', { name: command, exact: true });
  arm = (command: string) => this.page.getByRole('list', { name: /^Jobs on / }).getByRole('listitem').filter({ has: this.command(command) });
  choose = (command: string) => this.arm(command).getByRole('button', { name: command, exact: true }).click();
  /** With several rows the button also says the job: "Cancel, npm test". */
  action = (command: string, word: 'Output' | 'Cancel') =>
    this.arm(command).getByRole('button', { name: new RegExp(`^${word}(, .*)?$`) });

  /** As a person does: point at the row, then click what appears. */
  async act(command: string, word: 'Output' | 'Cancel') {
    await this.arm(command).getByRole('button', { name: command, exact: true }).hover();
    await this.action(command, word).click();
  }

  /** Whether a row's button can be seen: the row hides them until wanted. */
  seen = (button: Locator) => button.evaluate((el) => {
    for (let e: Element | null = el; e; e = e.parentElement) if (getComputedStyle(e).opacity === '0') return false;
    return true;
  });

  button = (name: string) => this.page.getByRole('button', { name, exact: true });
  press = (name: string) => this.button(name).click();
  text = (text: string | RegExp) => this.page.getByText(text);
  heading = (name: string) => this.page.getByRole('heading', { name, exact: true });
  /** The title of the page: the Mac on it. */
  title = (name: string) => this.page.getByRole('heading', { name, exact: true, level: 1 });

  /**
   * From now on, what starts to animate or to move. Read with moved(); it stays
   * empty when nothing does.
   */
  async watchMotion() {
    await this.page.evaluate(() => {
      const seen: string[] = [];
      (window as any).moved = seen;
      document.addEventListener('animationstart', (e) => seen.push(`animation ${e.animationName}`), true);
      document.addEventListener('transitionstart', (e) => seen.push(`transition ${e.propertyName}`), true);
    });
  }
  moved = () => this.page.evaluate(() => (window as any).moved as string[]);
}
