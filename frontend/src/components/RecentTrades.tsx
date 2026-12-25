import { useTradingStore } from '../store/useTradingStore';
import { NO_DATA } from '../lib/format';
import { money } from '../lib/money';
import { timeOfDay } from '../lib/time';

export function RecentTrades() {
  // Berlangganan yang dipakai saja, bukan setiap perubahan ticker.
  const recentTrades = useTradingStore((s) => s.recentTrades);
  const selectedSymbol = useTradingStore((s) => s.selectedSymbol);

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
      <div className="overflow-y-auto mt-2 h-[340px] select-none font-mono text-xs scrollbar-thin">
        <div className="space-y-1">
          {recentTrades.length === 0 && <div className="text-center text-gray-500 font-sans py-4">{NO_DATA}</div>}
          {recentTrades.map((trade, idx) => {
            // Determine price direction compared to previous trade (which is the next item in the array)
            const previous = recentTrades[idx + 1];
            const color = !previous ? 'text-gray-300' : trade.price_cents >= previous.price_cents ? 'text-trading-green' : 'text-trading-red';

            return (
              <div
                key={trade.id}
                className="grid grid-cols-3 text-right py-1 hover:bg-trading-darkBg transition-colors"
              >
                <span className={`text-left font-semibold ${color}`}>
                  {money(trade.price_cents)}
                </span>
                <span className="text-gray-300">{trade.quantity}</span>
                <span className="text-gray-500">
                  {timeOfDay(trade.executed_at)}
                </span>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
