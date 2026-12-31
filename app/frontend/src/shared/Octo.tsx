// The octopus, on a grid of 16. internal/menubar/menubar.m and
// assets/app-icon.svg draw the same one.
const HEAD = 'M5.5 .5H10.5L13.5 3.5V7L11.5 9H4.5L2.5 7V3.5ZM3.5 6V7H5.5V6ZM10.5 6V7H12.5V6Z';
const ARMS = 'M4.2 8V9.8L2.4 11.6H1V9.8M11.8 8V9.8L13.6 11.6H15V9.8M6.5 8.5V12L4.3 14.2H3M9.5 8.5V12L11.7 14.2H13';

/** `off` when its Mac is out of reach or stopped. */
export function Octo({ size, off }: { size: number; off?: boolean }) {
  return (
    <svg className={off ? 'octo off' : 'octo'} aria-hidden="true" width={size} height={size} viewBox="0 0 16 16">
      <path fill="currentColor" fillRule="evenodd" d={HEAD} />
      <path fill="none" stroke="currentColor" strokeWidth="1.3" d={ARMS} />
    </svg>
  );
}

/** The head alone, `size` wide: its arms are the jobs. It blinks while one runs. */
export function Head({ size, working }: { size: number; working?: boolean }) {
  return (
    <svg className="head" aria-hidden="true" width={size} height={size} viewBox="0 0 9 9">
      <path fill="currentColor" d="M2.6 0H6.4L9 2.6V6.4L6.4 9H2.6L0 6.4V2.6Z" />
      <path className={working ? 'eyes blink' : 'eyes'} d="M1.4 4.9H3.2V5.9H1.4ZM5.8 4.9H7.6V5.9H5.8Z" />
    </svg>
  );
}
