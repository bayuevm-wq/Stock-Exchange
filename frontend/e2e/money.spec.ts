import { percent } from '../src/lib/format';
import { money, parseCents, parseShares, sharesAffordable, sharesOwned } from '../src/lib/money';
import { expect, test } from './fixtures';

test('teks diubah ke sen tanpa pecahan biner', () => {
  const valid = { '0.29': 29, '1.15': 115, '12': 1200, '12.5': 1250, '.5': 50, '0.01': 1, '1000000': 100_000_000 };
  for (const [text, cents] of Object.entries(valid)) expect(parseCents(text), text).toBe(cents);
  for (const text of ['1.155', '-1', '', ' ', '.', '1e3', '1,5', 'abc']) {
    expect(parseCents(text), JSON.stringify(text)).toBeNull();
  }
  expect(parseShares('10')).toBe(10);
  for (const text of ['1.5', '0', '-1', '', '1e3']) expect(parseShares(text), JSON.stringify(text)).toBeNull();
});

test('tombol persen membulatkan lembar ke bawah', () => {
  expect(sharesAffordable(1_000_000, 25, 29)).toBe(8620); // $2.500 / $0,29 = 8620,68
  expect(sharesAffordable(1_000_000, 100, 17501)).toBe(57);
  expect(sharesAffordable(-500, 100, 100)).toBe(0);
  expect(sharesOwned(7, 50)).toBe(3);
});

test('sen diubah ke teks', () => {
  expect(money(0)).toBe('$0.00');
  expect(money(5)).toBe('$0.05');
  expect(money(123456789)).toBe('$1,234,567.89');
  expect(money(-1234)).toBe('-$12.34');
  expect(money(null)).toBe('Belum ada data');
});

test('persentase yang membulat ke nol tanpa tanda', () => {
  for (const value of [0, -0, -0.0001, 0.0049]) expect(percent(value)).toBe('0.00%');
  expect(percent(-0.006)).toBe('-0.01%');
  expect(percent(1.5)).toBe('+1.50%');
});
