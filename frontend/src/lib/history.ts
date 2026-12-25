// Riwayat dimuat per halaman, terbaru dulu. seq unik dan naik, jadi dipakai untuk
// menggabungkan halaman tanpa baris ganda.
export interface Page<T> {
  items: T[];
  next_cursor: string | null;
}

export interface Loaded<T> {
  items: T[];
  next: string | null; // kursor untuk yang lebih lama; null berarti sudah habis
}

// mergeLatest menambahkan baris baru dari halaman pertama ke yang sudah dimuat.
export function mergeLatest<T extends { seq: number }>(old: Loaded<T> | null, page: Page<T>): Loaded<T> {
  const fresh = { items: page.items, next: page.next_cursor };
  if (!old) return fresh;
  const newest = old.items[0]?.seq ?? 0;
  // Lebih dari satu halaman baru sejak terakhir dimuat: menyambungnya akan
  // meninggalkan lubang, jadi mulai lagi dari halaman pertama.
  if (page.next_cursor !== null && page.items.every((item) => item.seq > newest)) return fresh;
  return { items: [...page.items.filter((item) => item.seq > newest), ...old.items], next: old.next };
}

// appendOlder menambahkan halaman berikutnya di bawah yang sudah dimuat.
export function appendOlder<T extends { seq: number }>(old: Loaded<T>, page: Page<T>): Loaded<T> {
  const oldest = old.items[old.items.length - 1]?.seq ?? Infinity;
  return { items: [...old.items, ...page.items.filter((item) => item.seq < oldest)], next: page.next_cursor };
}
