import type { Browser, Page, WebSocketRoute } from '@playwright/test';
import { WEB_PORT } from './env';
import { expect, registerAndLogin, test } from './fixtures';

async function fakePortfolio(page: Page, balance: number, unrealized: number, realized: number) {
  await page.route('**/api/portfolio', route => route.fulfill({
    json: {
      balance_cents: balance,
      reserved_cents: 0,
      positions: [{ symbol: 'AAPL', quantity: 10, reserved_quantity: 0, cost_basis_cents: 1_750_000,
        unrealized_pnl_cents: unrealized, realized_pnl_cents: realized }],
    },
  }));
}

// Isi satu kartu portofolio: elemen tepat di bawah judulnya.
const card = (page: Page, title: string) => page.locator(`div:text-is("${title}") + div`);

test('rugi ditulis dengan tanda minus', async ({ page, backend }) => {
  void backend;
  await fakePortfolio(page, 900_000, -25_000, -12_345);
  await page.route('**/api/leaderboard', route => route.fulfill({
    json: [{ user_id: 1, username: 'rugi', balance_cents: 1, portfolio_value_cents: 0, total_equity_cents: 1,
      realized_pnl_cents: -500, unrealized_pnl_cents: -700 }],
  }));
  await registerAndLogin(page);

  await expect(card(page, 'Unrealized P&L')).toHaveText('-$250.00');
  await expect(card(page, 'Realized P&L')).toHaveText('-$123.45');
  const row = page.getByRole('row', { name: /^AAPL/ });
  await expect(row).toContainText('-$250.00');
  await expect(row).toContainText('-$123.45');
  await expect(page.locator('body')).not.toContainText('$-');

  await page.getByRole('button', { name: 'Leaderboard' }).click();
  const entry = page.getByRole('row', { name: /rugi/ });
  await expect(entry).toContainText('-$5.00');
  await expect(entry).toContainText('-$7.00');
});

test('perubahan yang membulat ke nol ditulis 0.00%', async ({ page, backend }) => {
  void backend;
  let socket: WebSocketRoute | undefined;
  let subscribed = false;
  await page.routeWebSocket(/\/ws(\?|$)/, ws => {
    socket = ws;
    ws.onMessage(() => { subscribed = true; });
  });
  await registerAndLogin(page);
  await expect.poll(() => subscribed).toBe(true);
  socket!.send(JSON.stringify({
    topic: 'market.ticker:AAPL',
    data: { symbol: 'AAPL', last_price_cents: 17500, price_change_cents: -1, percent_change: -0.0001,
      high_cents: 17501, low_cents: 17500, volume: 2, timestamp: new Date().toISOString() },
  }));

  const watch = page.getByRole('button', { name: /^AAPL/ });
  await expect(watch).toContainText('$175.00');
  await expect(watch).toContainText('0.00%');
  await expect(page.locator('body')).not.toContainText(/[+-]0\.00%/);
});

for (const width of [1280, 1440]) {
  test(`angka kartu portofolio muat di lebar ${width}`, async ({ page, backend }) => {
    void backend;
    await page.setViewportSize({ width, height: 900 });
    await fakePortfolio(page, 1_234_567_890, -123_456_789, -98_765_432);
    await registerAndLogin(page);
    await expect(card(page, 'Available Cash')).toHaveText('$12,345,678.90');

    for (const title of ['Net Asset Value (Equity)', 'Available Cash', 'Reserved Cash', 'Unrealized P&L', 'Realized P&L']) {
      const box = await card(page, title).evaluate(el => ({
        overflow: el.scrollWidth - el.clientWidth,
        lines: Math.round(el.clientHeight / parseFloat(getComputedStyle(el).lineHeight)),
      }));
      expect(box.overflow, `${title}: meluber`).toBeLessThanOrEqual(0);
      expect(box.lines, `${title}: terlipat`).toBe(1);
    }
  });
}

// Menggambar grafik dengan 50 candle mulai dari `start` di zona waktu tertentu.
async function chartImage(browser: Browser, timezoneId: string, start: string) {
  const context = await browser.newContext({
    timezoneId, locale: 'en-US', baseURL: `http://localhost:${WEB_PORT}`, viewport: { width: 1440, height: 900 },
  });
  const page = await context.newPage();
  await page.routeWebSocket(/\/ws(\?|$)/, () => {});
  await page.route('**/api/market/candles/AAPL', route => route.fulfill({
    json: Array.from({ length: 50 }, (_, i) => ({
      symbol: 'AAPL', timestamp: new Date(Date.parse(start) + i * 60_000).toISOString(),
      open_cents: 10000 + i, high_cents: 10010 + i, low_cents: 9990 + i, close_cents: 10005 + i, volume: 10,
    })),
  }));
  await registerAndLogin(page);
  await expect(page.getByText('Belum ada data').first()).toBeVisible();
  const chart = page.locator('.tv-lightweight-charts');
  await page.waitForTimeout(1000);
  const image = await chart.screenshot();
  await context.close();
  return image;
}

test('grafik menulis jam lokal', async ({ browser, backend }) => {
  void backend;
  // 02:05 UTC adalah 09:05 di Jakarta, jadi gambarnya harus sama persis dengan
  // candle 09:05 UTC yang dilihat dari UTC.
  const jakarta = await chartImage(browser, 'Asia/Jakarta', '2026-03-10T02:05:00Z');
  const utcSameClock = await chartImage(browser, 'UTC', '2026-03-10T09:05:00Z');
  const utcSameInstant = await chartImage(browser, 'UTC', '2026-03-10T02:05:00Z');

  expect(utcSameInstant.equals(utcSameClock), 'label waktu harus terlihat di gambar').toBe(false);
  expect(jakarta.equals(utcSameClock), 'jam di Jakarta harus 09:05').toBe(true);
});

test('form mengirim sen bulat dan tombol persen membulatkan ke bawah', async ({ page, backend }) => {
  void backend;
  await registerAndLogin(page);
  await expect(page.getByText('Available Balance:').locator('+ span')).toHaveText('$10,000.00');
  const price = page.locator('form input[step="0.01"]');
  const quantity = page.locator('form input[step="1"]');
  await price.fill('1.15');
  await page.getByRole('button', { name: '25%' }).click();
  await expect(quantity).toHaveValue('2173'); // $2.500 / $1,15 = 2173,9

  const sent = page.waitForRequest(r => r.url().endsWith('/api/orders') && r.method() === 'POST');
  await page.getByRole('button', { name: 'Buy AAPL' }).click();
  expect((await sent).postDataJSON()).toEqual(
    { symbol: 'AAPL', side: 'BUY', type: 'LIMIT', price_cents: 115, quantity: 2173, stop_price_cents: 0 });
  await expect(page.getByText('Order submitted')).toBeVisible();
});

test('dana terkunci terpisah, persen memakai yang bisa dipakai, posisi kosong tersembunyi', async ({ page, backend }) => {
  void backend;
  const position = (symbol: string, quantity: number, reserved: number, realized: number) => ({
    symbol, quantity, reserved_quantity: reserved, cost_basis_cents: quantity * 100,
    unrealized_pnl_cents: 0, realized_pnl_cents: realized,
  });
  await page.route('**/api/portfolio', route => route.fulfill({
    json: {
      balance_cents: 1_000_000, reserved_cents: 750_000,
      positions: [position('AAPL', 10, 4, 100), position('MSFT', 0, 0, 500)],
    },
  }));
  await registerAndLogin(page);

  await expect(card(page, 'Available Cash')).toHaveText('$2,500.00');
  await expect(card(page, 'Reserved Cash')).toHaveText('$7,500.00');
  // Laba posisi yang sudah habis tetap dihitung.
  await expect(card(page, 'Realized P&L')).toHaveText('$6.00');
  await expect(page.getByRole('row', { name: /^AAPL 10 4 / })).toBeVisible();
  await expect(page.getByRole('row', { name: /^MSFT/ })).toHaveCount(0);
  await expect(page.getByText('Open Positions (1)')).toBeVisible();

  const value = (label: string) => page.getByText(label, { exact: true }).locator('+ span');
  await expect(value('Available Balance:')).toHaveText('$2,500.00');
  await expect(value('Reserved in Orders:')).toHaveText('$7,500.00');
  await expect(value('Sellable AAPL:')).toHaveText('6 Shares');
  await expect(value('Locked AAPL:')).toHaveText('4 Shares');

  const quantity = page.locator('form input[step="1"]');
  await page.locator('form input[step="0.01"]').fill('10');
  await page.getByRole('button', { name: '100%' }).click();
  await expect(quantity).toHaveValue('250'); // $2.500 / $10
  await page.getByRole('button', { name: 'SELL', exact: true }).click();
  await page.getByRole('button', { name: '100%' }).click();
  await expect(quantity).toHaveValue('6');
});
