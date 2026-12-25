import type { Page } from '@playwright/test';
import { appendOlder, mergeLatest } from '../src/lib/history';
import { expect, registerAndLogin, test } from './fixtures';

const rows = (...seqs: number[]) => seqs.map((seq) => ({ seq }));
const seqs = (list: { items: { seq: number }[] }) => list.items.map((item) => item.seq);

test('halaman riwayat digabung tanpa baris ganda dan tanpa lubang', () => {
  const first = mergeLatest(null, { items: rows(5, 4), next_cursor: '4' });
  const two = appendOlder(first, { items: rows(3, 2), next_cursor: '2' });
  expect(seqs(two)).toEqual([5, 4, 3, 2]);
  // Ada order baru: ditambahkan di atas, yang sudah dimuat dan kursornya tetap.
  const newer = mergeLatest(two, { items: rows(6, 5), next_cursor: '5' });
  expect([seqs(newer), newer.next]).toEqual([[6, 5, 4, 3, 2], '2']);
  // Lebih dari satu halaman baru: mulai lagi, supaya tidak ada yang terlewat.
  const gap = mergeLatest(newer, { items: rows(20, 19), next_cursor: '19' });
  expect([seqs(gap), gap.next]).toEqual([[20, 19], '19']);
  // Riwayat kosong lalu terisi.
  const empty = mergeLatest(null, { items: rows(), next_cursor: null });
  expect(seqs(mergeLatest(empty, { items: rows(2, 1), next_cursor: null }))).toEqual([2, 1]);
});

// api memanggil server memakai token halaman, mengulang bila dibatasi lajunya.
async function api(page: Page, method: string, path: string, data?: object) {
  const token = await page.evaluate(() => localStorage.getItem('token'));
  for (;;) {
    const response = await page.request.fetch(`/api${path}`, { method, data, headers: { Authorization: `Bearer ${token}` } });
    if (response.status() !== 429) {
      expect(response.ok(), `${method} ${path}: ${response.status()}`).toBe(true);
      return response.json();
    }
    await page.waitForTimeout(200);
  }
}

const order = (page: Page, side: string, type: string, price: number) =>
  api(page, 'POST', '/orders', { symbol: 'AAPL', side, type, price_cents: price, quantity: 1 });

test('riwayat order dan transaksi dimuat per halaman', async ({ page, backend, consoleErrors }, testInfo) => {
  test.setTimeout(90_000);
  void backend;
  await registerAndLogin(page);

  await page.getByRole('button', { name: 'Order History' }).click();
  await expect(page.getByText('No completed order history.')).toBeVisible();

  for (let i = 0; i < 28; i++) {
    await order(page, 'BUY', 'MARKET', 0);
    await order(page, 'SELL', 'MARKET', 0);
  }
  for (let i = 0; i < 4; i++) {
    const { id } = await order(page, 'BUY', 'LIMIT', 1000);
    await api(page, 'DELETE', `/orders/AAPL/${id}`);
  }
  for (const [tab, path] of [['Order History', '/orders/history'], ['Trade History', '/trades/history']]) {
    let total = 0;
    for (let cursor = ''; ;) {
      const body = await api(page, 'GET', `${path}?limit=100${cursor}`);
      total += body.items.length;
      if (!body.next_cursor) break;
      cursor = `&cursor=${body.next_cursor}`;
    }
    expect(total).toBeGreaterThan(50);

    // Muat ulang, supaya yang tampil halaman pertama saja.
    await page.reload();
    await page.getByRole('button', { name: tab }).click();
    const shown = page.locator('tbody tr[data-seq]');
    const more = page.getByRole('button', { name: 'Muat lebih banyak' });
    await expect(shown).toHaveCount(50);
    await page.getByRole('button', { name: tab }).evaluate((el) => el.scrollIntoView({ block: 'start' }));
    await page.screenshot({ path: testInfo.outputPath(`${path.split('/')[1]}.png`) });
    await more.click();
    await expect(shown).toHaveCount(total);
    await expect(more).toBeHidden();

    // Order baru muncul di atas, tanpa baris ganda dan tanpa menutup halaman kedua.
    await order(page, 'BUY', 'MARKET', 0);
    await expect(shown).toHaveCount(total + 1);
    const keys = await shown.evaluateAll((all) => all.map((row) => Number(row.getAttribute('data-seq'))));
    expect(keys).toEqual([...new Set(keys)].sort((a, b) => b - a));
  }
  expect(consoleErrors).toEqual([]);
});
