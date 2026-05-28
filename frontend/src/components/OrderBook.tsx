import { useTradingStore, PriceLevel } from '../store/useTradingStore';

export function OrderBook() {
  const { orderBook, selectedSymbol } = useTradingStore();

  // If no orderBook state exists yet, mock some values so the screen is never empty/broken
  const bids = orderBook?.bids || generateMockLevels(selectedSymbol, 'bids');
  const asks = orderBook?.asks || generateMockLevels(selectedSymbol, 'asks');

  const bestBid = bids.length > 0 ? bids[0].price : 0.0;
  const bestAsk = asks.length > 0 ? asks[asks.length - 1].price : 0.0;
  const spread = bestAsk > 0 && bestBid > 0 ? bestAsk - bestBid : 0.0;
  const spreadPct = bestAsk > 0 ? (spread / bestAsk) * 100 : 0.0;

  // Calculate cumulative totals for depth bars
  let askTotal = 0;
  const asksWithTotal = [...asks].reverse().map(level => {
    askTotal += level.quantity;
    return { ...level, total: askTotal };
  }).reverse(); // Keep the render order: highest ask on top, lowest ask at bottom

  const maxAskTotal = askTotal || 1;

  let bidTotal = 0;
  const bidsWithTotal = bids.map(level => {
    bidTotal += level.quantity;
    return { ...level, total: bidTotal };
  });

  const maxBidTotal = bidTotal || 1;

  const handleLevelClick = (price: number) => {
    // Dispatch a custom event to pre-fill the price in TradeForm
    const event = new CustomEvent('prefill-trade-price', { detail: { price } });
    window.dispatchEvent(event);
  };

  return (
    <div className="flex flex-col h-full bg-trading-panelBg border border-trading-border rounded-xl p-4 text-white">
      <div className="text-xs font-semibold text-gray-500 uppercase tracking-wider mb-3">
        Order Book ({selectedSymbol})
      </div>

      {/* Grid Headers */}
      <div className="grid grid-cols-3 text-right text-xs font-semibold text-gray-500 pb-2 border-b border-trading-border">
        <span className="text-left">Price (USD)</span>
        <span>Size (Qty)</span>
        <span>Total</span>
      </div>

      {/* ASKS (Sellers) - Rendered top-down */}
      <div className="flex-1 overflow-hidden flex flex-col justify-end min-h-[150px] text-xs font-mono select-none">
        <div className="space-y-[1px]">
          {asksWithTotal.slice(-8).map((ask, index) => {
            const widthPct = (ask.total / maxAskTotal) * 100;
            return (
              <button
                key={`ask-${index}`}
                onClick={() => handleLevelClick(ask.price)}
                className="relative w-full grid grid-cols-3 text-right py-0.5 hover:bg-trading-border transition-colors group cursor-pointer"
              >
                {/* Horizontal Depth Bar */}
                <div
                  className="absolute inset-y-0 right-0 bg-red-500 bg-opacity-5 pointer-events-none transition-all duration-200"
                  style={{ width: `${widthPct}%` }}
                ></div>
                <span className="text-left text-trading-red font-semibold z-10 pl-1 group-hover:underline">
                  ${ask.price.toFixed(2)}
                </span>
                <span className="text-gray-300 z-10">{ask.quantity.toFixed(1)}</span>
                <span className="text-gray-500 z-10 pr-1">{ask.total.toFixed(1)}</span>
              </button>
            );
          })}
        </div>
      </div>

      {/* SPREAD BAR */}
      <div className="py-2.5 my-2 border-y border-trading-border flex items-center justify-between px-1 text-xs">
        <div className="flex items-baseline space-x-1.5">
          <span className={`text-base font-bold font-mono ${spread >= 0 ? 'text-trading-green' : 'text-trading-red'}`}>
            ${(bestBid > 0 ? (bestBid + bestAsk) / 2 : 100.0).toFixed(2)}
          </span>
          <span className="text-[10px] text-gray-400">Mid Price</span>
        </div>
        <div className="text-right">
          <div className="font-mono font-semibold text-gray-300">
            Diff: ${spread.toFixed(2)}
          </div>
          <div className="text-[10px] text-gray-500">
            Spread: {spreadPct.toFixed(3)}%
          </div>
        </div>
      </div>

      {/* BIDS (Buyers) - Rendered top-down */}
      <div className="flex-1 overflow-hidden flex flex-col justify-start min-h-[150px] text-xs font-mono select-none">
        <div className="space-y-[1px]">
          {bidsWithTotal.slice(0, 8).map((bid, index) => {
            const widthPct = (bid.total / maxBidTotal) * 100;
            return (
              <button
                key={`bid-${index}`}
                onClick={() => handleLevelClick(bid.price)}
                className="relative w-full grid grid-cols-3 text-right py-0.5 hover:bg-trading-border transition-colors group cursor-pointer"
              >
                {/* Horizontal Depth Bar */}
                <div
                  className="absolute inset-y-0 right-0 bg-green-500 bg-opacity-5 pointer-events-none transition-all duration-200"
                  style={{ width: `${widthPct}%` }}
                ></div>
                <span className="text-left text-trading-green font-semibold z-10 pl-1 group-hover:underline">
                  ${bid.price.toFixed(2)}
                </span>
                <span className="text-gray-300 z-10">{bid.quantity.toFixed(1)}</span>
                <span className="text-gray-500 z-10 pr-1">{bid.total.toFixed(1)}</span>
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}

// Helper: Generates realistic mock bid/ask levels based on current stock prices
function generateMockLevels(symbol: string, side: 'bids' | 'asks'): PriceLevel[] {
  const startPrices: Record<string, number> = {
    AAPL: 175.0,
    MSFT: 415.0,
    GOOG: 170.0,
    AMZN: 180.0,
    TSLA: 175.0,
  };

  const basePrice = startPrices[symbol] || 100.0;
  const levels = [];
  const spreadStart = side === 'bids' ? -0.05 : 0.05;

  for (let i = 0; i < 10; i++) {
    const offset = spreadStart + (side === 'bids' ? -i : i) * 0.15;
    levels.push({
      price: basePrice + offset,
      quantity: 50.0 + Math.random() * 450.0,
      orders_count: 1 + Math.floor(Math.random() * 5),
    });
  }

  // Bids are sorted descending (highest price level first)
  // Asks are sorted ascending (lowest price level first)
  if (side === 'bids') {
    levels.sort((a, b) => b.price - a.price);
  } else {
    levels.sort((a, b) => a.price - b.price);
  }

  return levels;
}
