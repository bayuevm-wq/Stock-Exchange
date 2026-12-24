import { useState } from 'react';
import { useTradingStore } from '../store/useTradingStore';
import { percent, roundPercent } from '../lib/format';
import { money } from '../lib/money';
import { Search, Flame, TrendingUp, TrendingDown, Star } from 'lucide-react';

export function WatchList() {
  const { tickers, selectedSymbol, setSelectedSymbol, priceTicks } = useTradingStore();
  const [search, setSearch] = useState('');

  const symbols = ['AAPL', 'MSFT', 'GOOG', 'AMZN', 'TSLA'];

  const filteredSymbols = symbols.filter(s => 
    s.toLowerCase().includes(search.toLowerCase())
  );

  return (
    <div className="flex flex-col h-full bg-trading-panelBg border-r border-trading-border text-white">
      {/* Search bar */}
      <div className="p-4 border-b border-trading-border">
        <div className="relative">
          <span className="absolute inset-y-0 left-0 flex items-center pl-3 text-gray-500">
            <Search size={16} />
          </span>
          <input
            type="text"
            placeholder="Search markets..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="w-full pl-9 pr-4 py-2 bg-trading-darkBg border border-trading-border rounded-lg text-sm placeholder-gray-500 focus:outline-none focus:border-trading-green text-white"
          />
        </div>
      </div>

      {/* Watchlist items */}
      <div className="flex-1 overflow-y-auto">
        <div className="px-4 py-2 text-xs font-semibold text-gray-500 uppercase tracking-wider flex items-center justify-between">
          <span>Market Tickers</span>
          <Flame size={12} className="text-orange-500" />
        </div>

        <div className="divide-y divide-trading-border">
          {filteredSymbols.map((symbol) => {
            const ticker = tickers[symbol];
            const isSelected = selectedSymbol === symbol;
            const tick = priceTicks[symbol] || 'flat';

            // Flash effect colors
            let flashClass = '';
            if (tick === 'up') flashClass = 'bg-green-500 bg-opacity-20 transition-all duration-300';
            else if (tick === 'down') flashClass = 'bg-red-500 bg-opacity-20 transition-all duration-300';

            const change = ticker?.percent_change;
            const isPositive = change != null && roundPercent(change) >= 0;
            const changeColor = change == null ? 'text-gray-500' : isPositive ? 'text-trading-green' : 'text-trading-red';

            return (
              <button
                key={symbol}
                onClick={() => setSelectedSymbol(symbol)}
                className={`w-full px-4 py-3.5 flex items-center justify-between text-left hover:bg-trading-darkBg transition-colors ${
                  isSelected ? 'bg-trading-darkBg border-l-2 border-trading-green' : ''
                } ${flashClass}`}
              >
                <div className="flex items-center space-x-2">
                  <Star size={14} className={isSelected ? 'text-yellow-500 fill-yellow-500' : 'text-gray-500'} />
                  <div>
                    <div className="font-bold text-sm">{symbol}</div>
                    <div className="text-xs text-gray-500 font-medium">USD</div>
                  </div>
                </div>

                <div className="text-right">
                  <div className="font-semibold text-sm font-mono">
                    {money(ticker?.last_price_cents)}
                  </div>
                  <div className={`text-xs flex items-center justify-end font-semibold mt-0.5 ${changeColor}`}>
                    {change != null && (isPositive ? (
                      <TrendingUp size={10} className="mr-0.5" />
                    ) : (
                      <TrendingDown size={10} className="mr-0.5" />
                    ))}
                    {percent(change)}
                  </div>
                </div>
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}
