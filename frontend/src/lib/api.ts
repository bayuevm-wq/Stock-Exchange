import { useTradingStore } from '../store/useTradingStore';

export const UNREACHABLE = 'Server tidak bisa dihubungi';

// request memanggil API. Hanya balasan 401 untuk token yang sedang dipakai yang
// mengeluarkan pengguna; server mati atau jaringan putus tidak.
export async function request(path: string, init: RequestInit = {}): Promise<Response | null> {
  const { token } = useTradingStore.getState();
  const headers = new Headers(init.headers);
  if (token) headers.set('Authorization', `Bearer ${token}`);
  try {
    const response = await fetch(`/api${path}`, { ...init, headers });
    const state = useTradingStore.getState();
    if (response.status === 401 && token && state.token === token) state.logout();
    return response;
  } catch {
    return null;
  }
}

// getJSON mengembalikan null bila datanya tidak bisa diambil.
export async function getJSON<T>(path: string): Promise<T | null> {
  const response = await request(path);
  if (!response?.ok) return null;
  return response.json().catch(() => null);
}
