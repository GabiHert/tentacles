// Builds the dev server once for the run. TENTACLES_DEVSERVER names one that
// is built already.
import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const repo = resolve(import.meta.dirname, '../../..');

export default function setup() {
  if (process.env.TENTACLES_DEVSERVER) return;
  const dir = mkdtempSync(join(tmpdir(), 'tentacles-e2e-bin-'));
  const bin = join(dir, 'devserver');
  execFileSync('go', ['build', '-o', bin, './cmd/tentacles-devserver'], {
    cwd: repo,
    stdio: 'inherit',
    env: { ...process.env, TENTACLES_HOME: dir },
  });
  process.env.TENTACLES_DEVSERVER = bin;
  return () => rmSync(dir, { recursive: true, force: true });
}
