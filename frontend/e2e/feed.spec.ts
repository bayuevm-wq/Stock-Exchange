import type { Page, WebSocketRoute } from '@playwright/test';
import { bookPanel, bookPrices, expect, registerAndLogin, test } from './fixtures';

// WebSocket tiruan, supaya isi order book pasti.
async function fakeFeed(page: Page) {
  const feed = { sockets: [] as WebSocketRoute[], sent: [] as string[] };
  await page.routeWebSocket(/\/ws(\?|$)/, ws => {
    feed.sockets.push(ws);
    ws.onMessage(m => feed.sent.push(String(m)));
  });
  return feed;
}

function book(symbol: string, mid: number) {
  const level = (dollars: number) => ({ price_cents: dollars * 100, quantity: 1, orders_count: 1 });
  return JSON.stringify({
    topic: `market.orderbook:${symbol}`,
    data: {
      symbol,
      bids: Array.from({ length: 10 }, (_, i) => level(mid - 1 - i)),
      asks: Array.from({ length: 10 }, (_, i) => level(mid + 1 + i)),
      timestamp: new Date().toISOString(),
    },
  });
}

test('ask terbaik ada di dekat spread', async ({ page, backend }) => {
  void backend;
  const feed = await fakeFeed(page);
  await registerAndLogin(page);
  await expect.poll(() => feed.sent.length).toBeGreaterThan(0);
  feed.sockets.at(-1)!.send(book('AAPL', 100));

  // Delapan ask termurah dari mahal ke murah, lalu delapan bid tertinggi.
  await expect.poll(() => bookPrices(page, 'AAPL')).toEqual(
    [108, 107, 106, 105, 104, 103, 102, 101, 99, 98, 97, 96, 95, 94, 93, 92]);
  await expect(bookPanel(page, 'AAPL')).toContainText('Diff: $2.00');
});

test('pindah saham: berhenti berlangganan dan abaikan pesan lama', async ({ page, backend }) => {
  void backend;
  const feed = await fakeFeed(page);
  await registerAndLogin(page);
  await expect.poll(() => feed.sent.length).toBeGreaterThan(0);
  await page.getByRole('button', { name: /^MSFT/ }).click();

  await expect.poll(() => feed.sent.join()).toContain('"unsubscribe","topic":"market.orderbook:AAPL"');
  expect(feed.sent.join()).toContain('"subscribe","topic":"market.orderbook:MSFT"');
  feed.sockets.at(-1)!.send(book('MSFT', 415));
  feed.sockets.at(-1)!.send(book('AAPL', 100));
  await page.waitForTimeout(500);
  const prices = await bookPrices(page, 'MSFT');
  expect(prices.length).toBe(16);
  expect(Math.min(...prices)).toBeGreaterThan(400);
});

test('logout tidak menyambung ulang WebSocket', async ({ page, backend }) => {
  void backend;
  const feed = await fakeFeed(page);
  await registerAndLogin(page);
  await expect.poll(() => feed.sent.length).toBeGreaterThan(0);
  await page.getByTitle('Log Out').click();
  const before = feed.sockets.length;
  await page.waitForTimeout(3000);
  expect(feed.sockets.length).toBe(before);
});

test('banyak pesan user.orders digabung dan keadaan terakhir dimuat', async ({ page, backend }) => {
  void backend;
  const feed = await fakeFeed(page);
  let balance = 111100;
  let requests = 0;
  await page.route('**/api/portfolio', async route => {
    requests++;
    const current = balance;
    await new Promise(r => setTimeout(r, 400)); // balasan lambat
    await route.fulfill({ json: { balance_cents: current, reserved_cents: 0, positions: [], total_equity_cents: current, realized_pnl_cents: 0, unrealized_pnl_cents: 0 } });
  });
  await registerAndLogin(page);
  await expect(page.getByText('$1,111.00').first()).toBeVisible();
  await expect.poll(() => feed.sent.length).toBeGreaterThan(0);

  const before = requests;
  const notify = () => feed.sockets.at(-1)!.send(JSON.stringify({ topic: 'user.orders', data: {} }));
  for (let i = 0; i < 50; i++) notify();
  await page.waitForTimeout(500); // muat ulang pertama sedang berjalan
  balance = 222200;
  for (let i = 0; i < 50; i++) notify();

  // Jauh lebih cepat daripada muat ulang berkala 5 detik.
  await expect(page.getByText('$2,222.00').first()).toBeVisible({ timeout: 2000 });
  expect(requests - before).toBeLessThanOrEqual(3);
});

test('daftar transaksi panjang menggulir di dalam panelnya', async ({ page, backend }) => {
  void backend;
  await fakeFeed(page);
  const trades = Array.from({ length: 100 }, (_, i) => ({
    id: `T${i}`, symbol: 'AAPL', price_cents: 10000, quantity: 1, executed_at: new Date(Date.now() - i).toISOString(),
  }));
  await page.route('**/api/market/trades/AAPL', route => route.fulfill({ json: trades }));
  await registerAndLogin(page);
  const panel = page.getByText('Recent Trades (AAPL)').locator('..');
  await expect.poll(() => panel.getByText('$100.00').count()).toBe(100);
  expect((await panel.boundingBox())!.height).toBeLessThan(700);
});

// Umpan tiruan, supaya kedua sisi pasti penuh (8 ask dan 8 bid).
test('order book terlihat di layar tanpa menggulir', async ({ page, backend }) => {
  void backend;
  const feed = await fakeFeed(page);
  await registerAndLogin(page);
  await expect.poll(() => feed.sent.length).toBeGreaterThan(0);
  feed.sockets.at(-1)!.send(book('AAPL', 100));
  const levels = bookPanel(page, 'AAPL').locator('button');
  await expect(levels).toHaveCount(16);
  for (const level of await levels.all()) {
    await expect(level).toBeInViewport({ timeout: 1000 });
  }
});

test('token dikirim sebagai pesan pertama, bukan di alamat', async ({ page, backend }) => {
  void backend;
  const feed = await fakeFeed(page);
  await registerAndLogin(page);
  await expect.poll(() => feed.sent.length).toBeGreaterThan(0);
  const token = await page.evaluate(() => localStorage.getItem('token'));
  expect(JSON.parse(feed.sent[0])).toEqual({ action: 'auth', token });
  expect(feed.sockets.at(-1)!.url()).toMatch(/\/ws$/);
});

test('token ditolak WebSocket: keluar dan tidak menyambung ulang', async ({ page, backend }) => {
  void backend;
  const feed = await fakeFeed(page);
  await registerAndLogin(page);
  await expect.poll(() => feed.sent.length).toBeGreaterThan(0);

  const before = feed.sockets.length;
  const socket = feed.sockets.at(-1)!;
  socket.send(JSON.stringify({ status: 'error', code: 'auth_failed', message: 'Invalid token' }));
  await socket.close();
  await expect(page.getByRole('button', { name: 'Connect Account' })).toBeVisible();
  await page.waitForTimeout(5000); // lebih dari dua jeda menyambung ulang
  expect(feed.sockets.length).toBe(before);
});
