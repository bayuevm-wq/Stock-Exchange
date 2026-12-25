// lightweight-charts menganggap waktu sebagai UTC, jadi label sumbu dan
// crosshair ditulis sendiri memakai jam lokal.
const clock = (date: Date) => date.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
const day = (date: Date) => date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });

// Label sumbu: jam, atau tanggal tepat di tengah malam lokal.
export function chartTick(seconds: number) {
  const date = new Date(seconds * 1000);
  return date.getHours() === 0 && date.getMinutes() === 0 ? day(date) : clock(date);
}

export function chartDateTime(seconds: number) {
  const date = new Date(seconds * 1000);
  return `${day(date)} ${clock(date)}`;
}

// Formatter untuk baris tabel dibuat sekali: toLocale*String dengan opsi membuat
// yang baru tiap dipanggil, terlalu mahal untuk tabel yang sering dirender.
const rowDay = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short' });
const rowClock = new Intl.DateTimeFormat([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });

export const timeOfDay = (iso: string) => rowClock.format(new Date(iso));

// Waktu lengkap di tabel riwayat. Order STOP yang batal sebelum terpicu tidak
// punya waktu.
export function dateTime(iso: string) {
  const date = new Date(iso);
  if (date.getFullYear() < 2000) return '—';
  return `${rowDay.format(date)} ${rowClock.format(date)}`;
}
