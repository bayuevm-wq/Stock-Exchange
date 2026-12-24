export const NO_DATA = 'Belum ada data';

type Value = number | null | undefined;

// Dibulatkan dulu, supaya -0,001 tidak menjadi "-0.00%" atau berwarna rugi.
export const roundPercent = (value: number) => Number(value.toFixed(2)) || 0;

export const percent = (value: Value) => {
  if (value == null) return NO_DATA;
  const rounded = roundPercent(value);
  return `${rounded > 0 ? '+' : ''}${rounded.toFixed(2)}%`;
};

export const volume = (value: Value) =>
  value == null ? NO_DATA : value.toLocaleString('en-US');
