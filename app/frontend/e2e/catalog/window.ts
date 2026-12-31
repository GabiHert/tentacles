// The window, by role and accessible name. A button that repeats in a list
// says its row in its name ("Check now, OrbStack", "Sign in, office").
//
// The rows of Extensions and of the Claude page have no accessible name of
// their own, so to read what one says, row() finds the innermost box that holds
// both its title and a button.
import type { Locator, Page } from '@playwright/test';
import { Rows } from './rows';

type TabName = 'Overview' | 'Jobs' | 'Extensions' | 'Settings';
const escaped = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

export class WindowScreen extends Rows {
  constructor(page: Page, private url: string) {
    super(page);
  }

  open = () => this.page.goto(`${this.url}/`);
  reload = () => this.page.reload();

  main = () => this.page.getByRole('main');
  nav = () => this.page.getByRole('navigation', { name: 'Macs' });
  /** A Mac in the side bar: its name, then how it is. */
  mac = (name: string) => this.nav().getByRole('button', { name: new RegExp(`^${name} ?[A-Z]`) });
  /** The same, in this mode: "office Maintenance". */
  macIs = (name: string, label: string) => new RegExp(`^${name} ?${label}$`);
  pickMac = (name: string) => this.mac(name).click();
  tab = (name: TabName) => this.main().getByRole('button', { name, exact: true });
  openTab = (name: TabName) => this.tab(name).click();

  /** The toast or the banner that says this. */
  says = (text: string | RegExp) => this.page.getByRole('status').filter({ hasText: text });
  banners = () => this.main().getByRole('status');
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

  /** The output on screen: that of the chosen job. */
  output = () => this.page.getByRole('log');
  /** The output of one job, named by its command. */
  outputOf = (command: string) => this.page.getByRole('log', { name: new RegExp(`^(Output of )?${escaped(command)}$`) });
  /** The box with a job's output and what can be done once it is over. */
  card = (command: string) => this.main().locator('section').filter({ has: this.page.getByRole('heading', { name: new RegExp(`^(Output of )?${escaped(command)}$`) }) }).last();
  /** A job in the table of the Jobs tab. */
  jobRow = (command: string) => this.main().getByRole('row').filter({ has: this.page.getByRole('button', { name: command, exact: true }) });
  picks = (command: string) => this.jobRow(command).getByRole('button', { name: command, exact: true });

  row = (title: string): Locator =>
    this.main()
      .locator('div, section')
      .filter({ has: this.page.getByText(title, { exact: true }) })
      .filter({ has: this.page.getByRole('button') })
      .last();

  toggle = (name: string) => this.page.getByRole('switch', { name });
  steps = () => this.page.getByRole('listitem');
  checkbox = (name: string | RegExp) => this.page.getByRole('checkbox', { name });

  /** The words of a control that something else lies over. */
  covered = (of: Locator) => of.evaluate((el) => [...el.querySelectorAll('span')].filter((s) => {
    const r = s.getBoundingClientRect();
    return !el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
  }).map((s) => s.textContent));
  /** Whether a cell's text is cut short. */
  cut = (cell: Locator) => cell.evaluate((el) => el.scrollWidth > el.clientWidth);

  /** The line of numbers at the foot of the Overview, which opens the charts. */
  numbers = () => this.main().getByRole('button', { name: /^CPU / });
  chart = (of: 'CPU' | 'Memory') => this.page.getByRole('img', { name: `${of}, last 10 minutes` });

  async startJob(folder: string, command: string) {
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
