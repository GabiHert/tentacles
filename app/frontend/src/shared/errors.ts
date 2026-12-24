// Every error code in words. A code without words shows the message.
import { ApiError } from '../api';

export interface Context {
  mac?: string;
  user?: string;
  path?: string;
  project?: string;
  /** The action was starting a job. */
  starting?: boolean;
}

export function errorText(error: unknown, c: Context = {}): string {
  const code = error instanceof ApiError ? error.code : 'failed';
  switch (code) {
    case 'password': return `That password is not right for the user ${c.user}.`;
    case 'notadmin': return `${c.user} is not an administrator there. In Users & Groups on that Mac, allow this user to administer it. Then try again.`;
    case 'connection': return `The connection to ${c.mac} dropped. Try again.`;
    case 'busy': return c.starting ? `A job is already running on ${c.mac}.` : (error as Error).message;
    case 'blocked': return `${c.mac} cannot take jobs now.`;
    case 'nofolder': return 'There is no such folder on your Mac.';
    case 'badpath': return 'Use a path inside the project, such as dist or model.pt.';
    case 'missingpath': return `There is no ${c.path} in the copy of ${c.project} on ${c.mac}.`;
    case 'badtoken': return 'Claude refused that token. Create another one and paste it whole.';
    case 'badname': return 'Use lowercase letters, digits and dashes.';
    default: return error instanceof Error && error.message ? error.message : 'Something went wrong.';
  }
}

export const codeOf = (error: unknown) => (error instanceof ApiError ? error.code : 'failed');
