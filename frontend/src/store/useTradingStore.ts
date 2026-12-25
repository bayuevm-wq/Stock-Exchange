import { create } from 'zustand';
import type { Loaded } from '../lib/history';

// Semua kolom *_cents adalah sen bulat; quantity dan volume adalah lembar utuh.
export interface PriceLevel {
  price_cents: number;
  quantity: number;
  orders_count: number;
}

export interface OrderBook {
  symbol: string;
  bids: PriceLevel[];
  asks: PriceLevel[];
  timestamp: string;
}

// null berarti server belum punya datanya.
export interface MarketTicker {
  symbol: string;
  last_price_cents: number | null;
  price_change_cents: number | null;
  percent_change: number | null;
  high_cents: number | null;
  low_cents: number | null;
  volume: number | null;
  timestamp: string | null;
}

export interface Trade {
  id: string;
  symbol: string;
  price_cents: number;
  quantity: number;
  executed_at: string;
}

export interface Order {
  id: string;
  user_id: number;
  symbol: string;
  side: 'BUY' | 'SELL';
  type: 'LIMIT' | 'MARKET' | 'STOP';
  price_cents: number;
  quantity: number;
  filled_quantity: number;
  stop_price_cents?: number;
  status: 'PENDING' | 'PARTIALLY_FILLED' | 'FILLED' | 'CANCELLED' | 'REJECTED';
  created_at: string;
}

// Order yang sudah final, dengan nomor urutnya di riwayat.
export interface HistoryOrder extends Order {
  seq: number;
}

// Satu transaksi milik pengguna sendiri, tanpa lawannya.
export interface UserTrade {
  seq: number;
  executed_at: string;
  symbol: string;
  side: 'BUY' | 'SELL';
  price_cents: number;
  quantity: number;
  value_cents: number;
}

export interface Position {
  user_id: number;
  symbol: string;
  quantity: number;
  reserved_quantity: number; // dikunci order jual aktif
  cost_basis_cents: number;
  realized_pnl_cents: number;
  unrealized_pnl_cents: number;
}

export interface User {
  id: number;
  username: string;
}

export interface LeaderboardEntry {
  user_id: number;
  username: string;
  balance_cents: number;
  portfolio_value_cents: number;
  total_equity_cents: number;
  realized_pnl_cents: number;
  unrealized_pnl_cents: number;
}

export interface Candlestick {
  symbol: string;
  timestamp: string;
  open_cents: number;
  high_cents: number;
  low_cents: number;
  close_cents: number;
  volume: number;
}

// Data akun bernilai null sampai server mengirimkannya.
const emptyAccount = {
  balance: null,
  reserved: null,
  positions: null,
  openOrders: null,
  orderHistory: null,
  tradeHistory: null,
};

const emptyMarket = { orderBook: null, recentTrades: [], candles: [] };

interface TradingState {
  token: string | null;
  user: User | null;
  selectedSymbol: string;
  tickers: Record<string, MarketTicker>;
  orderBook: OrderBook | null;
  recentTrades: Trade[];
  candles: Candlestick[];
  balance: number | null; // total, termasuk yang terkunci
  reserved: number | null;
  positions: Position[] | null;
  openOrders: Order[] | null;
  orderHistory: Loaded<HistoryOrder> | null;
  tradeHistory: Loaded<UserTrade> | null;
  leaderboard: LeaderboardEntry[] | null;
  priceTicks: Record<string, 'up' | 'down' | 'flat'>;

  // Actions
  login: (token: string, user: User) => void;
  logout: () => void;
  setSelectedSymbol: (symbol: string) => void;
  updateTicker: (ticker: MarketTicker) => void;
  setOrderBook: (orderBook: OrderBook) => void;
  mergeTrades: (trades: Trade[]) => void;
  mergeCandles: (candles: Candlestick[]) => void;
  setLeaderboard: (leaderboard: LeaderboardEntry[]) => void;
  resetMarket: () => void;
}

// Dana yang bisa dipakai: total dikurangi yang dikunci order beli aktif.
export const availableCash = (state: { balance: number | null; reserved: number | null }) =>
  state.balance === null || state.reserved === null ? null : state.balance - state.reserved;

const storedUser = (): User | null => {
  const raw = localStorage.getItem('user');
  if (!raw) return null;
  const { id, username } = JSON.parse(raw);
  return { id, username };
};

export const useTradingStore = create<TradingState>((set) => ({
  token: localStorage.getItem('token'),
  user: storedUser(),
  selectedSymbol: 'AAPL',
  tickers: {},
  leaderboard: null,
  priceTicks: {},
  ...emptyAccount,
  ...emptyMarket,

  login: (token, { id, username }) => {
    localStorage.setItem('token', token);
    localStorage.setItem('user', JSON.stringify({ id, username }));
    set({ token, user: { id, username }, ...emptyAccount });
  },

  logout: () => {
    localStorage.removeItem('token');
    localStorage.removeItem('user');
    set({ token: null, user: null, tickers: {}, ...emptyAccount, ...emptyMarket });
  },

  setSelectedSymbol: (selectedSymbol) =>
    set((state) => (selectedSymbol === state.selectedSymbol ? {} : { selectedSymbol, ...emptyMarket })),

  updateTicker: (ticker) => set((state) => {
    const before = state.tickers[ticker.symbol]?.last_price_cents;
    let tick: 'up' | 'down' | 'flat' = 'flat';
    if (before != null && ticker.last_price_cents != null) {
      if (ticker.last_price_cents > before) tick = 'up';
      else if (ticker.last_price_cents < before) tick = 'down';
    }
    return {
      tickers: { ...state.tickers, [ticker.symbol]: ticker },
      priceTicks: { ...state.priceTicks, [ticker.symbol]: tick }
    };
  }),

  setOrderBook: (orderBook) => set({ orderBook }),

  // Terbaru di depan; gabungan data awal dan siaran tanpa kembar.
  mergeTrades: (trades) => set((state) => {
    const byKey = new Map([...state.recentTrades, ...trades].map((t) => [t.id, t]));
    const recentTrades = [...byKey.values()]
      .sort((a, b) => Date.parse(b.executed_at) - Date.parse(a.executed_at))
      .slice(0, 100);
    return { recentTrades };
  }),

  // Satu candle per menit, urut naik. Volume candle hanya bertambah, jadi yang
  // terbesar adalah yang terbaru.
  mergeCandles: (candles) => set((state) => {
    const byTime = new Map(state.candles.map((c) => [c.timestamp, c]));
    for (const candle of candles) {
      const known = byTime.get(candle.timestamp);
      if (!known || candle.volume >= known.volume) byTime.set(candle.timestamp, candle);
    }
    const merged = [...byTime.values()].sort((a, b) => Date.parse(a.timestamp) - Date.parse(b.timestamp));
    return { candles: merged.slice(-500) };
  }),

  setLeaderboard: (leaderboard) => set({ leaderboard }),

  resetMarket: () => set({ tickers: {}, priceTicks: {}, ...emptyMarket }),
}));
