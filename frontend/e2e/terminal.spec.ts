import { bookPrices, expect, registerAndLogin, test } from './fixtures';

test('daftar, login, terminal tampil tanpa error konsol', async ({ page, backend, consoleErrors }) => {
  void backend;
  await registerAndLogin(page);
  await expect(page.getByText('Order Book (AAPL)')).toBeVisible();
  await expect(page.locator('canvas').first()).toBeVisible();
  await expect.poll(async () => (await bookPrices(page, 'AAPL')).length).toBeGreaterThan(5);
  await page.waitForTimeout(3000);
  expect(consoleErrors).toEqual([]);
});

test('pindah ke MSFT mengganti order book', async ({ page, backend, consoleErrors }) => {
  void backend;
  await registerAndLogin(page);
  await page.getByRole('button', { name: /^MSFT/ }).click();
  await expect.poll(async () => (await bookPrices(page, 'MSFT')).length).toBeGreaterThan(5);
  // Cukup lama untuk beberapa pembaruan: semua harga harus tetap harga MSFT.
  for (let i = 0; i < 6; i++) {
    for (const price of await bookPrices(page, 'MSFT')) {
      expect(price).toBeGreaterThan(415 * 0.85);
      expect(price).toBeLessThan(415 * 1.15);
    }
    await page.waitForTimeout(500);
  }
  expect(consoleErrors).toEqual([]);
});

test('server mati: tetap login dan menulis Belum ada data', async ({ page, backend }) => {
  await registerAndLogin(page);
  await backend.stop();

  await expect(page.getByText('Terputus')).toBeVisible();
  await page.waitForTimeout(6000); // lewati satu siklus muat ulang
  await expect(page.getByTitle('Log Out')).toBeVisible();

  await page.reload();
  await expect(page.getByTitle('Log Out')).toBeVisible();
  await expect(page.getByText('Terputus')).toBeVisible();
  await expect(page.getByText('Belum ada data').first()).toBeVisible();
  // Tidak ada angka pengganti: tanpa data, tidak ada harga atau persentase.
  await expect(page.locator('body')).not.toContainText(/\$\s?\d|\d%\s*(\n|$)|[+-]\d+\.\d+%/);
});

test('server menyala ulang: tetap login dengan saldo yang sama', async ({ page, backend }) => {
  await registerAndLogin(page);
  const balance = page.getByText('Available Balance:').locator('+ span');
  await expect(balance).toHaveText('$10,000.00');
  await backend.stop();
  await backend.start();
  await expect(page.getByText('Terputus')).toBeHidden({ timeout: 15_000 });
  await page.reload();
  await expect(balance).toHaveText('$10,000.00');
  await expect(page.getByTitle('Log Out')).toBeVisible();
});
