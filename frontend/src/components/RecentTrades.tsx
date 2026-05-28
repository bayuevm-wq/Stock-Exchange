import { useTradingStore } from '../store/useTradingStore';

export function RecentTrades() {
  const { recentTrades, selectedSymbol } = useTradingStore();

  // If no live trades received yet, mock some so the terminal looks full and professional
  const displayTrades = recentTrades.length > 0 ? recentTrades : generateMockTrades(selectedSymbol);

  return (
    <div className="flex flex-col h-full bg-trading-panelBg border border-trading-border rounded-xl p-4 text-white">
      <div className="text-xs font-semibold text-gray-500 uppercase tracking-wider mb-3">
        Recent Trades ({selectedSymbol})
      </div>

      {/* Grid Headers */}
      <div className="grid grid-cols-3 text-right text-xs font-semibold text-gray-500 pb-2 border-b border-trading-border">
        <span className="text-left">Price (USD)</span>
        <span>Size (Qty)</span>
        <span>Time</span>
      </div>

      {/* Trade Feed */}
      <div className="flex-1 overflow-y-auto mt-2 h-[340px] select-none font-mono text-xs scrollbar-thin">
        <div className="space-y-1">
          {displayTrades.map((trade, idx) => {
            // Determine price direction compared to previous trade (which is the next item in the array)
            const nextTrade = displayTrades[idx + 1];
            const isUp = nextTrade ? trade.price >= nextTrade.price : Math.random() > 0.5;

            return (
              <div
                key={trade.id || idx}
                className="grid grid-cols-3 text-right py-1 hover:bg-trading-darkBg transition-colors"
              >
                <span className={`text-left font-semibold ${isUp ? 'text-trading-green' : 'text-trading-red'}`}>
                  ${trade.price.toFixed(2)}
                </span>
                <span className="text-gray-300">{trade.quantity.toFixed(1)}</span>
                <span className="text-gray-500">
                  {new Date(trade.executed_at).toLocaleTimeString([], { hour12: false })}
                </span>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}

// Helper: Generates list of dummy trades when websocket has not broadcasted any yet
function generateMockTrades(symbol: string): any[] {
  const startPrices: Record<string, number> = {
    AAPL: 175.0,
    MSFT: 415.0,
    GOOG: 170.0,
    AMZN: 180.0,
    TSLA: 175.0,
  };

  const basePrice = startPrices[symbol] || 100.0;
  const list = [];
  let currentPrice = basePrice;
  const now = new Date();

  for (let i = 0; i < 20; i++) {
    const time = new Date(now.getTime() - i * 4000);
    const change = (Math.random() - 0.5) * 0.40;
    const price = currentPrice + change;
    const quantity = 5.0 + Math.random() * 95.0;

    list.push({
      id: `TRD-MOCK-${i}-${symbol}`,
      symbol,
      price,
      quantity,
      executed_at: time.toISOString(),
    });

    currentPrice = price;
  }

  return list;
}
