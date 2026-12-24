import { useTradingStore } from '../store/useTradingStore';
import type { PriceLevel } from '../store/useTradingStore';
import { NO_DATA } from '../lib/format';
import { money } from '../lib/money';

// Jumlah kumulatif dihitung dari harga terbaik ke luar.
function withTotals(levels: PriceLevel[]) {
  let total = 0;
  return levels.map(level => {
    total += level.quantity;
    return { ...level, total };
  });
}

export function OrderBook() {
  const { orderBook, selectedSymbol } = useTradingStore();

  const bids = orderBook?.bids ?? [];
  const asks = orderBook?.asks ?? [];

  // Server mengirim bid dari tertinggi dan ask dari terendah: elemen pertama
  // keduanya adalah yang terbaik.
  const bestBid = bids[0]?.price_cents;
  const bestAsk = asks[0]?.price_cents;
  const hasBoth = bestBid !== undefined && bestAsk !== undefined;
  const spread = hasBoth ? bestAsk - bestBid : null;
  const mid = hasBoth ? (bestBid + bestAsk) / 2 : null;

  const asksWithTotal = withTotals(asks.slice(0, 8));
  const maxAskTotal = asksWithTotal.at(-1)?.total || 1;

  const bidsWithTotal = withTotals(bids.slice(0, 8));
  const maxBidTotal = bidsWithTotal.at(-1)?.total || 1;

  const handleLevelClick = (priceCents: number) => {
    // Dispatch a custom event to pre-fill the price in TradeForm
    const event = new CustomEvent('prefill-trade-price', { detail: { price_cents: priceCents } });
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
          {asksWithTotal.length === 0 && <div className="text-center text-gray-500 font-sans">{NO_DATA}</div>}
          {[...asksWithTotal].reverse().map((ask) => {
            const widthPct = (ask.total / maxAskTotal) * 100;
            return (
              <button
                key={ask.price_cents}
                onClick={() => handleLevelClick(ask.price_cents)}
                className="relative w-full grid grid-cols-3 text-right py-0.5 hover:bg-trading-border transition-colors group cursor-pointer"
              >
                {/* Horizontal Depth Bar */}
                <div
                  className="absolute inset-y-0 right-0 bg-red-500 bg-opacity-5 pointer-events-none transition-all duration-200"
                  style={{ width: `${widthPct}%` }}
                ></div>
                <span className="text-left text-trading-red font-semibold z-10 pl-1 group-hover:underline">
                  {money(ask.price_cents)}
                </span>
                <span className="text-gray-300 z-10">{ask.quantity}</span>
                <span className="text-gray-500 z-10 pr-1">{ask.total}</span>
              </button>
            );
          })}
        </div>
      </div>

      {/* SPREAD BAR */}
      <div className="py-2.5 my-2 border-y border-trading-border flex items-center justify-between px-1 text-xs">
        <div className="flex items-baseline space-x-1.5">
          <span className="text-base font-bold font-mono text-trading-green">
            {money(mid)}
          </span>
          <span className="text-[10px] text-gray-400">Mid Price</span>
        </div>
        <div className="text-right">
          <div className="font-mono font-semibold text-gray-300">
            Diff: {money(spread)}
          </div>
          <div className="text-[10px] text-gray-500">
            Spread: {spread === null ? NO_DATA : `${((spread / bestAsk!) * 100).toFixed(3)}%`}
          </div>
        </div>
      </div>

      {/* BIDS (Buyers) - Rendered top-down */}
      <div className="flex-1 overflow-hidden flex flex-col justify-start min-h-[150px] text-xs font-mono select-none">
        <div className="space-y-[1px]">
          {bidsWithTotal.length === 0 && <div className="text-center text-gray-500 font-sans">{NO_DATA}</div>}
          {bidsWithTotal.map((bid) => {
            const widthPct = (bid.total / maxBidTotal) * 100;
            return (
              <button
                key={bid.price_cents}
                onClick={() => handleLevelClick(bid.price_cents)}
                className="relative w-full grid grid-cols-3 text-right py-0.5 hover:bg-trading-border transition-colors group cursor-pointer"
              >
                {/* Horizontal Depth Bar */}
                <div
                  className="absolute inset-y-0 right-0 bg-green-500 bg-opacity-5 pointer-events-none transition-all duration-200"
                  style={{ width: `${widthPct}%` }}
                ></div>
                <span className="text-left text-trading-green font-semibold z-10 pl-1 group-hover:underline">
                  {money(bid.price_cents)}
                </span>
                <span className="text-gray-300 z-10">{bid.quantity}</span>
                <span className="text-gray-500 z-10 pr-1">{bid.total}</span>
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}
