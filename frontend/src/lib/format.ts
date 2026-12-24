export const NO_DATA = 'Belum ada data';

type Value = number | null | undefined;

export const percent = (value: Value) => (value == null ? NO_DATA : `${value >= 0 ? '+' : ''}${value.toFixed(2)}%`);

export const volume = (value: Value) =>
  value == null ? NO_DATA : value.toLocaleString('en-US');
