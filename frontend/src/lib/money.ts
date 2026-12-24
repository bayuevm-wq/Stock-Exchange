// Satu-satunya tempat mengubah teks ke sen dan sen ke teks. Server menyimpan
// uang sebagai sen bulat, jadi di sini tidak ada perkalian pecahan.
import { NO_DATA } from './format';

type Cents = number | null | undefined;

// parseCents membaca "12", "12.3", atau "12.34" lewat pemisahan string.
// Teks lain (kosong, negatif, lebih dari dua desimal) menghasilkan null.
export function parseCents(text: string): number | null {
  const match = /^(\d*)(?:\.(\d{0,2}))?$/.exec(text.trim());
  if (!match || !(match[1] || match[2])) return null;
  const cents = Number(match[1] || '0') * 100 + Number((match[2] ?? '').padEnd(2, '0'));
  return Number.isSafeInteger(cents) ? cents : null;
}

// parseShares hanya menerima lembar utuh yang lebih dari nol.
export function parseShares(text: string): number | null {
  const shares = /^\d+$/.test(text.trim()) ? Number(text) : 0;
  return Number.isSafeInteger(shares) && shares > 0 ? shares : null;
}

// Lembar dari tombol persen selalu dibulatkan ke bawah.
export const sharesAffordable = (balanceCents: number, percent: number, priceCents: number) =>
  Math.max(0, Math.floor((balanceCents * percent) / (priceCents * 100)));

// Batas harga order MARKET beli, sama dengan server: ask terbaik ditambah 5%,
// dibulatkan ke atas.
export const marketBuyLimit = (bestAskCents: number) => Math.ceil((bestAskCents * 105) / 100);

export const sharesOwned = (shares: number, percent: number) => Math.floor((shares * percent) / 100);

function split(cents: number) {
  const whole = Math.abs(Math.round(cents));
  return { sign: Math.round(cents) < 0 ? '-' : '', dollars: Math.floor(whole / 100), rest: String(whole % 100).padStart(2, '0') };
}

// centsToInput menghasilkan teks untuk kolom isian: "1234.50".
export function centsToInput(cents: number) {
  const { sign, dollars, rest } = split(cents);
  return `${sign}${dollars}.${rest}`;
}

// money menghasilkan teks untuk dibaca: "-$1,234.50".
export function money(cents: Cents) {
  if (cents == null) return NO_DATA;
  const { sign, dollars, rest } = split(cents);
  return `${sign}$${dollars.toLocaleString('en-US')}.${rest}`;
}
