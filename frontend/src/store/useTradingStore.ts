import { create } from 'zustand';

export interface PriceLevel {
  price: number;
  quantity: number;
  orders_count: number;
}

export interface OrderBook {
  symbol: string;
  bids: PriceLevel[];
  asks: PriceLevel[];
  timestamp: string;
}

export interface MarketTicker {
  symbol: string;
  last_price: number;
  price_change: number;
  percent_change: number;
  high: number;
  low: number;
  volume: number;
  timestamp: string;
}

export interface Trade {
  id: string;
  buyer_id: number;
  seller_id: number;
  symbol: string;
  price: number;
  quantity: number;
  buyer_order_id: string;
  seller_order_id: string;
  executed_at: string;
}

export interface Order {
  id: string;
  user_id: number;
  symbol: string;
  side: 'BUY' | 'SELL';
  type: 'LIMIT' | 'MARKET' | 'STOP';
  price: number;
  quantity: number;
  filled_quantity: number;
  stop_price?: number;
  status: 'PENDING' | 'PARTIALLY_FILLED' | 'FILLED' | 'CANCELLED' | 'REJECTED';
  created_at: string;
}

export interface Position {
  user_id: number;
  symbol: string;
  quantity: number;
  average_entry_price: number;
  realized_pnl: number;
  unrealized_pnl: number;
}

export interface User {
  id: number;
  username: string;
  balance: number;
}

export interface LeaderboardEntry {
  user_id: number;
  username: string;
  balance: number;
  portfolio_value: number;
  total_equity: number;
  realized_pnl: number;
  unrealized_pnl: number;
}

export interface Candlestick {
  symbol: string;
  timestamp: string;
  open: number;
  high: number;
  low: number;
  close: number;
  volume: number;
}

interface TradingState {
  token: string | null;
  user: User | null;
  selectedSymbol: string;
  tickers: Record<string, MarketTicker>;
  orderBook: OrderBook | null;
  recentTrades: Trade[];
  openOrders: Order[];
  orderHistory: Order[];
  positions: Position[];
  candles: Candlestick[];
  leaderboard: LeaderboardEntry[];
  priceTicks: Record<string, 'up' | 'down' | 'flat'>;

  // Actions
  setToken: (token: string | null) => void;
  setUser: (user: User | null) => void;
  setSelectedSymbol: (symbol: string) => void;
  updateTicker: (ticker: MarketTicker) => void;
  setOrderBook: (orderBook: OrderBook | null) => void;
  addTrade: (trade: Trade) => void;
  setOpenOrders: (orders: Order[]) => void;
  addOpenOrder: (order: Order) => void;
  setOrderHistory: (history: Order[]) => void;
  setPositions: (positions: Position[]) => void;
  setLeaderboard: (leaderboard: LeaderboardEntry[]) => void;
  setCandles: (candles: Candlestick[]) => void;
  updateCandle: (candle: Candlestick) => void;
}

export const useTradingStore = create<TradingState>((set) => ({
  token: localStorage.getItem('token'),
  user: localStorage.getItem('user') ? JSON.parse(localStorage.getItem('user')!) : null,
  selectedSymbol: 'AAPL',
  tickers: {},
  orderBook: null,
  recentTrades: [],
  openOrders: [],
  orderHistory: [],
  positions: [],
  candles: [],
  leaderboard: [],
  priceTicks: {},

  setToken: (token) => {
    if (token) localStorage.setItem('token', token);
    else localStorage.removeItem('token');
    set({ token });
  },

  setUser: (user) => {
    if (user) localStorage.setItem('user', JSON.stringify(user));
    else localStorage.removeItem('user');
    set({ user });
  },

  setSelectedSymbol: (selectedSymbol) => set({ selectedSymbol, orderBook: null, recentTrades: [], candles: [] }),

  updateTicker: (ticker) => set((state) => {
    const prev = state.tickers[ticker.symbol];
    let tick: 'up' | 'down' | 'flat' = 'flat';
    if (prev) {
      if (ticker.last_price > prev.last_price) tick = 'up';
      else if (ticker.last_price < prev.last_price) tick = 'down';
    }
    return {
      tickers: { ...state.tickers, [ticker.symbol]: ticker },
      priceTicks: { ...state.priceTicks, [ticker.symbol]: tick }
    };
  }),

  setOrderBook: (orderBook) => set({ orderBook }),

  addTrade: (trade) => set((state) => {
    if (trade.symbol !== state.selectedSymbol) return {};
    
    // Check ticker updates from trade
    const prevTicker = state.tickers[trade.symbol];
    let newTick: 'up' | 'down' | 'flat' = 'flat';
    let updatedTicker = prevTicker;
    
    if (prevTicker) {
      if (trade.price > prevTicker.last_price) newTick = 'up';
      else if (trade.price < prevTicker.last_price) newTick = 'down';
      
      updatedTicker = {
        ...prevTicker,
        last_price: trade.price,
        timestamp: trade.executed_at,
        volume: prevTicker.volume + trade.quantity
      };
    }

    const nextTrades = [trade, ...state.recentTrades].slice(0, 100);
    return {
      recentTrades: nextTrades,
      priceTicks: { ...state.priceTicks, [trade.symbol]: newTick },
      tickers: updatedTicker ? { ...state.tickers, [trade.symbol]: updatedTicker } : state.tickers
    };
  }),

  setOpenOrders: (openOrders) => set({ openOrders }),
  
  addOpenOrder: (order) => set((state) => ({
    openOrders: [order, ...state.openOrders]
  })),

  setOrderHistory: (orderHistory) => set({ orderHistory }),
  setPositions: (positions) => set({ positions }),
  setLeaderboard: (leaderboard) => set({ leaderboard }),
  setCandles: (candles) => set({ candles }),

  updateCandle: (candle) => set((state) => {
    if (candle.symbol !== state.selectedSymbol) return {};
    const candlesList = [...state.candles];
    if (candlesList.length === 0) {
      return { candles: [candle] };
    }
    
    const last = candlesList[candlesList.length - 1];
    if (last.timestamp === candle.timestamp) {
      candlesList[candlesList.length - 1] = candle; // update current candle
    } else {
      candlesList.push(candle); // add new candle
    }
    
    return { candles: candlesList.slice(-500) }; // cap at 500
  })
}));
