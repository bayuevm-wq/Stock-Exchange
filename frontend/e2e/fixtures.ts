import { spawn, type ChildProcess } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { resolve } from 'node:path';
import { test as base, expect, type Page } from '@playwright/test';
import { BACKEND_PORT, BINARY } from './env';

// Kunci acak per proses tes; tidak ada kunci yang tersimpan di repo.
const jwtSecret = randomBytes(32).toString('base64');

export class Backend {
  private process?: ChildProcess;

  async start() {
    this.process = spawn(resolve(BINARY), [], {
      // ALLOWED_ORIGINS kosong: web harus lolos lewat aturan asal yang sama.
      env: { ...process.env, HOST: '127.0.0.1', PORT: String(BACKEND_PORT), JWT_SECRET: jwtSecret, ALLOWED_ORIGINS: '',
        DATABASE_URL: process.env.E2E_DATABASE_URL },
      stdio: 'ignore',
    });
    await expect
      .poll(() => fetch(`http://127.0.0.1:${BACKEND_PORT}/api/market/ticker/AAPL`).then(r => r.ok, () => false))
      .toBe(true);
  }

  async stop() {
    const child = this.process;
    if (!child || child.exitCode !== null || child.signalCode !== null) return;
    const exited = new Promise(r => child.once('exit', r));
    child.kill('SIGKILL');
    await exited;
  }
}

export const test = base.extend<{ backend: Backend; consoleErrors: string[] }>({
  backend: async ({ context }, provide) => {
    const backend = new Backend();
    await backend.start();
    await provide(backend);
    // Halaman ditutup dulu, supaya tidak mencoba menyambung ke server mati.
    await context.close();
    await backend.stop();
  },
  consoleErrors: async ({ page }, provide) => {
    const errors: string[] = [];
    page.on('console', m => { if (m.type() === 'error' || m.type() === 'warning') errors.push(m.text()); });
    page.on('pageerror', e => errors.push(e.message));
    await provide(errors);
  },
});

export { expect };

export async function registerAndLogin(page: Page) {
  const username = `uji${Date.now()}`;
  await page.goto('/');
  await page.getByRole('button', { name: 'Sign Up' }).click();
  await page.getByPlaceholder('Enter username').fill(username);
  await page.getByPlaceholder('Enter password').fill('rahasia-tes');
  await page.getByRole('button', { name: 'Register Account' }).click();
  await expect(page.getByText('Account created successfully')).toBeVisible();
  await page.getByRole('button', { name: 'Connect Account' }).click();
  await expect(page.getByTitle('Log Out')).toBeVisible();
  return username;
}

export const bookPanel = (page: Page, symbol: string) => page.getByText(`Order Book (${symbol})`).locator('..');

export async function bookPrices(page: Page, symbol: string) {
  const texts = await bookPanel(page, symbol).locator('button > span:first-of-type').allInnerTexts();
  return texts.map(t => Number(t.replace(/[$,]/g, '')));
}
