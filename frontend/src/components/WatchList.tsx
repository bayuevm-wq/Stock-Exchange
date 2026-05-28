import { useState } from 'react';
import { useTradingStore } from '../store/useTradingStore';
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

            const price = ticker?.last_price || 0.0;
            // Since we need to mock price changes if tickers are not loaded:
            const defaultPrices: Record<string, number> = {
              AAPL: 175.0,
              MSFT: 415.0,
              GOOG: 170.0,
              AMZN: 180.0,
              TSLA: 175.0
            };
            const displayPrice = price > 0 ? price : defaultPrices[symbol] || 100.0;
            
            // Calculate a dummy change for styling if backend hasn't generated one yet
            const pctChange = ticker ? ticker.percent_change : (symbol === 'AAPL' || symbol === 'TSLA' ? 1.25 : -0.45);
            const isPositive = pctChange >= 0;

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
                    ${displayPrice.toFixed(2)}
                  </div>
                  <div className={`text-xs flex items-center justify-end font-semibold mt-0.5 ${
                    isPositive ? 'text-trading-green' : 'text-trading-red'
                  }`}>
                    {isPositive ? (
                      <TrendingUp size={10} className="mr-0.5" />
                    ) : (
                      <TrendingDown size={10} className="mr-0.5" />
                    )}
                    {isPositive ? '+' : ''}{pctChange.toFixed(2)}%
                  </div>
                </div>
              </button>
            );
          })}
        </div>
      </div>

      {/* Market Sentiment Summary */}
      <div className="p-4 border-t border-trading-border bg-trading-darkBg bg-opacity-40">
        <div className="text-xs font-semibold text-gray-500 uppercase mb-2">Market Sentiment</div>
        <div className="flex justify-between text-xs text-gray-400 mb-1">
          <span>Bullish (65%)</span>
          <span>Bearish (35%)</span>
        </div>
        <div className="w-full h-1.5 bg-trading-border rounded-full overflow-hidden flex">
          <div className="h-full bg-trading-green" style={{ width: '65%' }}></div>
          <div className="h-full bg-trading-red" style={{ width: '35%' }}></div>
        </div>
      </div>
    </div>
  );
}
