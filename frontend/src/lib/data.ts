import { useTradingStore } from '../store/useTradingStore';
import type { Candlestick, HistoryOrder, Order, OrderBook, Position, Trade, UserTrade } from '../store/useTradingStore';
import { getJSON } from './api';
import { coalesce } from './coalesce';
import { appendOlder, mergeLatest, type Page } from './history';

// Satu-satunya jalan memuat ulang data akun, supaya balasan lama tidak pernah
// menimpa balasan baru dan rate limiter tidak kebanjiran.
export const refreshAccount = coalesce(async () => {
  const { token } = useTradingStore.getState();
  if (!token) return;
  // Riwayat bisa menunggu penulisan database, jadi tidak menahan yang lain.
  const history = Promise.all([
    getJSON<Page<HistoryOrder>>(historyPaths.orderHistory),
    getJSON<Page<UserTrade>>(historyPaths.tradeHistory),
  ]);
  const [portfolio, openOrders] = await Promise.all([
    getJSON<{ balance_cents: number; reserved_cents: number; positions: Position[] | null }>('/portfolio'),
    getJSON<Order[]>('/orders/open'),
  ]);
  if (useTradingStore.getState().token !== token) return;
  // Yang gagal dimuat dibiarkan: data terakhir tetap tampil.
  useTradingStore.setState({
    ...(portfolio && { balance: portfolio.balance_cents, reserved: portfolio.reserved_cents, positions: portfolio.positions ?? [] }),
    ...(openOrders && { openOrders }),
  });

  const [orders, trades] = await history;
  if (useTradingStore.getState().token !== token) return;
  useTradingStore.setState((state) => ({
    ...(orders && { orderHistory: mergeLatest(state.orderHistory, orders) }),
    ...(trades && { tradeHistory: mergeLatest(state.tradeHistory, trades) }),
  }));
});

const historyPaths = { orderHistory: '/orders/history', tradeHistory: '/trades/history' };
export type HistoryKey = keyof typeof historyPaths;

// loadMore mengambil halaman yang lebih lama. false berarti gagal dimuat.
export async function loadMore(list: HistoryKey) {
  const { token, [list]: before } = useTradingStore.getState();
  if (!before?.next) return true;
  const page = await getJSON<Page<HistoryOrder & UserTrade>>(`${historyPaths[list]}?cursor=${before.next}`);
  if (!page) return false;
  useTradingStore.setState((state) => {
    const current = state[list];
    // Pengguna sudah berganti, atau daftarnya sudah dimulai ulang.
    if (state.token !== token || current?.next !== before.next) return {};
    return { [list]: appendOlder<{ seq: number }>(current, page) };
  });
  return true;
}

// loadMarket mengambil data awal satu saham; pembaruannya datang lewat WebSocket.
export async function loadMarket(symbol: string) {
  const [candles, trades, orderBook] = await Promise.all([
    getJSON<Candlestick[]>(`/market/candles/${symbol}`),
    getJSON<Trade[]>(`/market/trades/${symbol}`),
    getJSON<OrderBook>(`/market/orderbook/${symbol}`),
  ]);
  const state = useTradingStore.getState();
  if (state.selectedSymbol !== symbol) return;
  if (candles) state.mergeCandles(candles);
  if (trades) state.mergeTrades(trades);
  // Snapshot dari WebSocket yang sudah ada lebih baru daripada balasan ini.
  if (orderBook && !state.orderBook && (orderBook.bids.length || orderBook.asks.length)) {
    state.setOrderBook(orderBook);
  }
}
