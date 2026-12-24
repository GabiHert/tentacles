// Click-through journeys: the built screens and the real service, against fake
// Macs. Chrome is the one installed on this Mac, so nothing is downloaded.
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { defineConfig, devices } from '@playwright/test';

// Workers read this file again: they must find the folder the first one made.
process.env.TENTACLES_E2E_OUT ??= mkdtempSync(join(tmpdir(), 'tentacles-e2e-out-'));

export default defineConfig({
  testDir: './journeys',
  outputDir: process.env.TENTACLES_E2E_OUT,
  globalSetup: './setup.ts',
  workers: 1,
  timeout: 120_000,
  expect: { timeout: 15_000 },
  reporter: 'list',
  use: {
    ...devices['Desktop Chrome'],
    channel: 'chrome',
    viewport: { width: 1180, height: 840 },
    actionTimeout: 15_000,
  },
});
