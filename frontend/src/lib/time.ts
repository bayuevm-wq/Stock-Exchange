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
