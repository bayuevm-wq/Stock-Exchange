import { useState } from 'react';
import { useTradingStore } from './store/useTradingStore';
import { useWebSocket } from './hooks/useWebSocket';
import { Auth } from './components/Auth';
import { WatchList } from './components/WatchList';
import { TradingChart } from './components/TradingChart';
import { OrderBook } from './components/OrderBook';
import { TradeForm } from './components/TradeForm';
import { Portfolio } from './components/Portfolio';
import { Leaderboard } from './components/Leaderboard';
import { AdminPanel } from './components/AdminPanel';
import { RecentTrades } from './components/RecentTrades';
import { 
  TrendingUp, 
  TrendingDown, 
  LogOut, 
  Terminal, 
  Trophy, 
  Sliders, 
  User as UserIcon, 
  Wifi, 
  WifiOff, 
  Sun, 
  Moon 
} from 'lucide-react';

export default function App() {
  const { 
    token, 
    user, 
    selectedSymbol, 
    tickers, 
    setToken, 
    setUser,
    priceTicks 
  } = useTradingStore();

  // Start Real-Time WebSocket stream
  const { status } = useWebSocket();

  // Layout Tab management
  const [activeTab, setActiveTab] = useState<'terminal' | 'leaderboard' | 'admin'>('terminal');
  const [theme, setTheme] = useState<'dark' | 'light'>('dark');

  const handleLogout = () => {
    setToken(null);
    setUser(null);
  };

  const toggleTheme = () => {
    const nextTheme = theme === 'dark' ? 'light' : 'dark';
    setTheme(nextTheme);
    if (nextTheme === 'dark') {
      document.documentElement.classList.add('dark');
    } else {
      document.documentElement.classList.remove('dark');
    }
  };

  // Get active ticker stats
  const activeTicker = tickers[selectedSymbol];
  const lastPrice = activeTicker?.last_price || (selectedSymbol === 'AAPL' ? 175.0 : 100.0);
  const pctChange = activeTicker ? activeTicker.percent_change : 1.25;
  const high = activeTicker ? activeTicker.high : lastPrice * 1.02;
  const low = activeTicker ? activeTicker.low : lastPrice * 0.98;
  const volume = activeTicker ? activeTicker.volume : 250000;
  const isPositive = pctChange >= 0;

  const tick = priceTicks[selectedSymbol] || 'flat';
  let priceColor = 'text-white';
  if (tick === 'up') priceColor = 'text-trading-green font-bold transition-colors duration-200';
  else if (tick === 'down') priceColor = 'text-trading-red font-bold transition-colors duration-200';

  if (!token) {
    return (
      <div className="min-h-screen bg-trading-darkBg flex flex-col justify-center py-12 sm:px-6 lg:px-8">
        <Auth />
      </div>
    );
  }

  return (
    <div className={`min-h-screen ${theme === 'dark' ? 'bg-[#0b0e11]' : 'bg-gray-100'} flex flex-col transition-colors duration-200`}>
      {/* TOP NAVBAR */}
      <header className="bg-[#12161a] border-b border-trading-border px-4 py-3 flex items-center justify-between text-white shadow-md">
        <div className="flex items-center space-x-6">
          {/* Logo */}
          <div className="flex items-center space-x-1.5">
            <div className="w-8 h-8 rounded-lg bg-trading-green flex items-center justify-center font-bold text-white shadow-lg shadow-trading-green/20">
              AG
            </div>
            <span className="text-lg font-black tracking-tight">AG<span className="text-trading-green">EX</span></span>
          </div>

          {/* Navigation Tabs */}
          <nav className="flex space-x-1 bg-trading-darkBg p-1 rounded-lg text-xs font-bold">
            <button
              onClick={() => setActiveTab('terminal')}
              className={`flex items-center space-x-1.5 px-3.5 py-1.5 rounded-md transition-all ${
                activeTab === 'terminal' 
                  ? 'bg-trading-panelBg text-white' 
                  : 'text-gray-500 hover:text-gray-300'
              }`}
            >
              <Terminal size={14} />
              <span>Trading Terminal</span>
            </button>

            <button
              onClick={() => setActiveTab('leaderboard')}
              className={`flex items-center space-x-1.5 px-3.5 py-1.5 rounded-md transition-all ${
                activeTab === 'leaderboard' 
                  ? 'bg-trading-panelBg text-white' 
                  : 'text-gray-500 hover:text-gray-300'
              }`}
            >
              <Trophy size={14} />
              <span>Leaderboard</span>
            </button>

            <button
              onClick={() => setActiveTab('admin')}
              className={`flex items-center space-x-1.5 px-3.5 py-1.5 rounded-md transition-all ${
                activeTab === 'admin' 
                  ? 'bg-trading-panelBg text-white' 
                  : 'text-gray-500 hover:text-gray-300'
              }`}
            >
              <Sliders size={14} />
              <span>Market Admin</span>
            </button>
          </nav>
        </div>

        {/* Selected Stock Ticker Tape */}
        {activeTab === 'terminal' && (
          <div className="hidden lg:flex items-center space-x-6 text-xs border-l border-trading-border pl-6">
            <div>
              <div className="text-gray-500 font-semibold mb-0.5">Symbol</div>
              <div className="font-bold">{selectedSymbol}/USD</div>
            </div>
            <div>
              <div className="text-gray-500 font-semibold mb-0.5">Last Price</div>
              <div className={`font-bold font-mono text-sm ${priceColor}`}>
                ${lastPrice.toFixed(2)}
              </div>
            </div>
            <div>
              <div className="text-gray-500 font-semibold mb-0.5">24h Change</div>
              <div className={`font-bold font-mono flex items-center ${isPositive ? 'text-trading-green' : 'text-trading-red'}`}>
                {isPositive ? <TrendingUp size={12} className="mr-0.5" /> : <TrendingDown size={12} className="mr-0.5" />}
                {isPositive ? '+' : ''}{pctChange.toFixed(2)}%
              </div>
            </div>
            <div>
              <div className="text-gray-500 font-semibold mb-0.5">24h High</div>
              <div className="font-bold font-mono">${high.toFixed(2)}</div>
            </div>
            <div>
              <div className="text-gray-500 font-semibold mb-0.5">24h Low</div>
              <div className="font-bold font-mono">${low.toFixed(2)}</div>
            </div>
            <div>
              <div className="text-gray-500 font-semibold mb-0.5">24h Volume</div>
              <div className="font-bold font-mono">{volume.toLocaleString(undefined, { maximumFractionDigits: 0 })}</div>
            </div>
          </div>
        )}

        {/* Right Nav Options */}
        <div className="flex items-center space-x-4">
          {/* WS Connection Status */}
          <div className="flex items-center space-x-1 text-xs">
            {status === 'connected' ? (
              <span className="flex items-center space-x-1 text-trading-green font-bold">
                <Wifi size={14} />
                <span className="hidden sm:inline">Live</span>
              </span>
            ) : status === 'connecting' ? (
              <span className="flex items-center space-x-1 text-yellow-500 font-bold">
                <span className="w-1.5 h-1.5 bg-yellow-500 rounded-full animate-ping"></span>
                <span className="hidden sm:inline">Reconnecting</span>
              </span>
            ) : (
              <span className="flex items-center space-x-1 text-trading-red font-bold">
                <WifiOff size={14} />
                <span className="hidden sm:inline">Offline</span>
              </span>
            )}
          </div>

          {/* Theme toggle */}
          <button 
            onClick={toggleTheme}
            className="p-1.5 bg-trading-darkBg hover:bg-trading-border rounded-lg text-gray-400 hover:text-white transition-colors"
          >
            {theme === 'dark' ? <Sun size={14} /> : <Moon size={14} />}
          </button>

          {/* User portfolio summary */}
          <div className="flex items-center space-x-2 border-l border-trading-border pl-4">
            <div className="w-8 h-8 rounded-full bg-trading-darkBg flex items-center justify-center text-gray-300">
              <UserIcon size={16} />
            </div>
            <div className="hidden sm:block text-left text-xs">
              <div className="font-bold text-white leading-tight">{user?.username}</div>
              <div className="text-trading-green font-mono font-semibold">
                ${user?.balance.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
              </div>
            </div>
          </div>

          {/* Logout */}
          <button
            onClick={handleLogout}
            className="p-2 bg-trading-darkBg hover:bg-trading-border text-gray-400 hover:text-trading-red rounded-lg transition-colors"
            title="Log Out"
          >
            <LogOut size={16} />
          </button>
        </div>
      </header>

      {/* MAIN VIEW AREA */}
      <main className="flex-1 p-4 overflow-hidden flex flex-col">
        {activeTab === 'terminal' && (
          <div className="flex-1 grid grid-cols-1 lg:grid-cols-4 gap-4 h-full overflow-y-auto lg:overflow-hidden">
            {/* Left sidebar: Watchlist */}
            <div className="lg:col-span-1 h-full lg:overflow-hidden rounded-xl border border-trading-border shadow-lg">
              <WatchList />
            </div>

            {/* Center Area: Chart, OrderForm, Portfolio */}
            <div className="lg:col-span-2 flex flex-col space-y-4 h-full overflow-y-auto lg:overflow-y-scroll pb-12 pr-1 scrollbar-none">
              {/* Chart */}
              <TradingChart />

              {/* Order Form & Positions split */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <TradeForm />
                <RecentTrades />
              </div>

              {/* Portfolio */}
              <Portfolio />
            </div>

            {/* Right Panel: Order Book */}
            <div className="lg:col-span-1 h-full lg:overflow-hidden rounded-xl border border-trading-border shadow-lg">
              <OrderBook />
            </div>
          </div>
        )}

        {activeTab === 'leaderboard' && (
          <div className="max-w-6xl mx-auto w-full py-6">
            <Leaderboard />
          </div>
        )}

        {activeTab === 'admin' && (
          <div className="max-w-6xl mx-auto w-full py-6">
            <AdminPanel />
          </div>
        )}
      </main>
    </div>
  );
}
