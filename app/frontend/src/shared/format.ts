// Numbers and times as the app words them. Everything relative is relative to
// the state's own clock, so a screen is the same wherever it is drawn.

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`;

export function duration(seconds: number): string {
  if (seconds < 60) return 'less than a minute';
  const min = Math.floor(seconds / 60);
  if (min < 60) return `${min} min`;
  const hours = Math.floor(min / 60);
  if (hours < 24) return min % 60 ? `${hours} h ${min % 60} min` : `${hours} h`;
  const days = plural(Math.floor(hours / 24), 'day');
  return hours % 24 ? `${days}, ${plural(hours % 24, 'hour')}` : days;
}

export const secondsBetween = (from: string, to: string) => Math.max(0, (Date.parse(to) - Date.parse(from)) / 1000);

export function clock(iso: string): string {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** "today at 09:40", "yesterday at 09:40" or "Dec 3 at 09:40". */
export function when(iso: string, now: string): string {
  const d = new Date(iso);
  const today = new Date(now);
  const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1);
  const day =
    d.toDateString() === today.toDateString() ? 'today'
    : d.toDateString() === yesterday.toDateString() ? 'yesterday'
    : `${months[d.getMonth()]} ${d.getDate()}`;
  return `${day} at ${clock(iso)}`;
}

const trim = (n: number) => (n < 10 ? String(Number(n.toFixed(1))) : String(Math.round(n)));

/** Decimal gigabytes without the unit: "5.1", "11". */
export const gb = (bytes: number) => trim(bytes / 1e9);
export const size = (bytes: number) => `${gb(bytes)} GB`;
/** Memory is sold in binary units. */
export const memorySize = (bytes: number) => `${Math.round(bytes / 2 ** 30)} GB`;

export const percent = (used: number, total: number) => (total > 0 ? Math.min(100, Math.round((used / total) * 100)) : 0);

export const stripAnsi = (text: string) =>
  // eslint-disable-next-line no-control-regex
  text.replace(/\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[ -/]*[0-~])/g, '');
