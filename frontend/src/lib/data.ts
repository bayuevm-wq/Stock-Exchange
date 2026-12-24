import { useTradingStore } from '../store/useTradingStore';
import type { Candlestick, Order, OrderBook, Position, Trade } from '../store/useTradingStore';
import { getJSON } from './api';
import { coalesce } from './coalesce';

// Satu-satunya jalan memuat ulang data akun, supaya balasan lama tidak pernah
// menimpa balasan baru dan rate limiter tidak kebanjiran.
export const refreshAccount = coalesce(async () => {
  const { token } = useTradingStore.getState();
  if (!token) return;
  const [portfolio, openOrders, orderHistory] = await Promise.all([
    getJSON<{ balance_cents: number; reserved_cents: number; positions: Position[] | null }>('/portfolio'),
    getJSON<Order[]>('/orders/open'),
    getJSON<Order[]>('/orders/history'),
  ]);
  if (useTradingStore.getState().token !== token) return;
  // Yang gagal dimuat dibiarkan: data terakhir tetap tampil.
  useTradingStore.setState({
    ...(portfolio && { balance: portfolio.balance_cents, reserved: portfolio.reserved_cents, positions: portfolio.positions ?? [] }),
    ...(openOrders && { openOrders }),
    ...(orderHistory && { orderHistory }),
  });
});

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
