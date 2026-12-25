// The window, by role and accessible name. A button that repeats in a list
// says its row in its name ("Check now, OrbStack", "Sign in, office").
//
// The rows themselves have no accessible name, so to read what a row says,
// row() finds the innermost box that holds both its title and a button.
import type { Locator, Page } from '@playwright/test';

export class WindowScreen {
  constructor(readonly page: Page, private url: string) {}

  open = () => this.page.goto(`${this.url}/`);
  reload = () => this.page.reload();

  main = () => this.page.getByRole('main');
  nav = () => this.page.getByRole('navigation', { name: 'Macs' });
  /** A Mac in the side bar; its name ends with the mode. */
  mac = (name: string) => this.nav().getByRole('button', { name: new RegExp(`^${name} `) });
  pickMac = (name: string) => this.mac(name).click();
  /** The title of the page; a Mac's name is also a group title in its Settings. */
  title = (name: string) => this.page.getByRole('heading', { name, exact: true, level: 1 });
  heading = (name: string) => this.page.getByRole('heading', { name, exact: true });
  tab = (name: 'Overview' | 'Jobs' | 'Extensions' | 'Settings') => this.main().getByRole('button', { name, exact: true });
  openTab = (name: 'Overview' | 'Jobs' | 'Extensions' | 'Settings') => this.tab(name).click();

  button = (name: string) => this.page.getByRole('button', { name, exact: true });
  press = (name: string) => this.button(name).click();
  text = (text: string | RegExp) => this.page.getByText(text);
  /** The toast or the banner that says this. */
  says = (text: string | RegExp) => this.page.getByRole('status').filter({ hasText: text });
  alert = () => this.page.getByRole('alert');

  dialog = (title?: string) => this.page.getByRole('dialog', title ? { name: title } : {});
  field = (label: string) => this.page.getByLabel(label, { exact: true });
  fill = (label: string, value: string) => this.field(label).fill(value);
  /** Types as a person does, after clicking the field. */
  type = async (label: string, value: string) => {
    await this.field(label).click();
    await this.field(label).pressSequentially(value, { delay: 10 });
  };
  answer = (button: string) => this.dialog().getByRole('button', { name: button, exact: true }).click();

  addMac = () => this.nav().getByRole('button', { name: 'Add a Mac' }).click();
  claudePage = () => this.nav().getByRole('button', { name: /^Claude and MCP/ }).click();

  /** The finished or running job on screen. */
  output = () => this.page.getByRole('log');
  /** The output of one job's card, when there are several. */
  outputOf = (command: string) => this.page.getByRole('log', { name: command, exact: true });
  jobRow = (command: string) => this.main().getByRole('row').filter({ hasText: command });
  /** The button of a job in the table; pressed for the job on screen. */
  picks = (command: string) => this.jobRow(command).getByRole('button', { name: command, exact: true });

  row = (title: string): Locator =>
    this.main()
      .locator('div, section')
      .filter({ has: this.page.getByText(title, { exact: true }) })
      .filter({ has: this.page.getByRole('button') })
      .last();

  /** The card of a job: the box headed by its command. */
  card = (command: string) => this.main().locator('section').filter({ has: this.page.getByRole('heading', { name: command, exact: true }) });

  toggle = (name: string) => this.page.getByRole('switch', { name });
  steps = () => this.page.getByRole('listitem');
  checkbox = (name: string | RegExp) => this.page.getByRole('checkbox', { name });

  async startJob(mac: string, folder: string, command: string) {
    await this.press('New job');
    await this.type('Project folder', folder);
    await this.type('Command', command);
    await this.answer('Start job');
  }

  /** Presses Tab until the control has focus, as a keyboard user would. */
  async tabTo(target: Locator, limit = 60) {
    for (let i = 0; i < limit; i++) {
      await this.page.keyboard.press('Tab');
      if (await target.evaluate((el) => el === document.activeElement)) return;
    }
    throw new Error(`Tab never reached ${target}`);
  }
}
