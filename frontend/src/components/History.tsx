import { memo, useState } from 'react';
import { CheckSquare, ShieldAlert } from 'lucide-react';
import { loadMore, type HistoryKey } from '../lib/data';
import { NO_DATA } from '../lib/format';
import { money } from '../lib/money';
import { dateTime } from '../lib/time';
import { useTradingStore } from '../store/useTradingStore';

const headRow = 'text-gray-500 font-semibold border-b border-trading-border pb-2.5';
const bodyRow = 'hover:bg-trading-darkBg hover:bg-opacity-25 transition-colors';
const sideColor = (side: 'BUY' | 'SELL') => (side === 'BUY' ? 'text-trading-green' : 'text-trading-red');

function Empty({ columns, loaded, message }: { columns: number; loaded: boolean; message: string }) {
  return (
    <tr>
      <td colSpan={columns} className="text-center py-8 text-gray-500 font-sans">
        {loaded ? message : NO_DATA}
      </td>
    </tr>
  );
}

function LoadMore({ list }: { list: HistoryKey }) {
  const next = useTradingStore((s) => s[list]?.next);
  const [state, setState] = useState<'idle' | 'loading' | 'failed'>('idle');
  if (!next) return null;

  const load = async () => {
    setState('loading');
    setState((await loadMore(list)) ? 'idle' : 'failed');
  };

  return (
    <div className="flex flex-col items-center space-y-1 pt-3">
      <button
        onClick={load}
        disabled={state === 'loading'}
        className="px-4 py-1.5 rounded-lg border border-trading-border text-xs font-semibold text-gray-300 hover:bg-trading-darkBg disabled:opacity-50"
      >
        Muat lebih banyak
      </button>
      {state === 'failed' && <span className="text-xs text-trading-red">Gagal memuat. Coba lagi.</span>}
    </div>
  );
}

// memo: induknya dirender ulang tiap pesan WebSocket, sedangkan tabel ini hanya
// perlu berubah saat riwayatnya berubah.
export const OrderHistory = memo(function OrderHistory() {
  const history = useTradingStore((s) => s.orderHistory);

  return (
    <>
      <table className="w-full text-left text-xs border-collapse">
        <thead>
          <tr className={headRow}>
            <th className="py-2.5">Symbol</th>
            <th>Side</th>
            <th>Type</th>
            <th>Price</th>
            <th>Size (Shares)</th>
            <th>Filled</th>
            <th>Status</th>
            <th>Order Time</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-trading-border font-mono">
          {!history?.items.length ? (
            <Empty columns={8} loaded={!!history} message="No completed order history." />
          ) : (
            history.items.map((order) => (
              <tr key={order.seq} data-seq={order.seq} className={bodyRow}>
                <td className="py-3.5 font-bold font-sans text-sm">{order.symbol}</td>
                <td className={`font-bold ${sideColor(order.side)}`}>{order.side}</td>
                <td>{order.type}</td>
                <td>{order.type === 'MARKET' ? 'MARKET' : money(order.price_cents)}</td>
                <td>{order.quantity}</td>
                <td>{order.filled_quantity}</td>
                <td className="flex items-center space-x-1 mt-3">
                  {order.status === 'FILLED' ? (
                    <CheckSquare size={12} className="text-trading-green shrink-0" />
                  ) : (
                    <ShieldAlert size={12} className="text-gray-500 shrink-0" />
                  )}
                  <span className={`text-[10px] uppercase font-bold font-sans ${
                    order.status === 'FILLED' ? 'text-trading-green' : 'text-gray-500'
                  }`}>
                    {order.status}
                  </span>
                </td>
                <td className="text-gray-500 whitespace-nowrap">{dateTime(order.created_at)}</td>
              </tr>
            ))
          )}
        </tbody>
      </table>
      <LoadMore list="orderHistory" />
    </>
  );
});

export const TradeHistory = memo(function TradeHistory() {
  const history = useTradingStore((s) => s.tradeHistory);

  return (
    <>
      <table className="w-full text-left text-xs border-collapse">
        <thead>
          <tr className={headRow}>
            <th className="py-2.5">Time</th>
            <th>Symbol</th>
            <th>Side</th>
            <th>Price</th>
            <th>Size (Shares)</th>
            <th>Value</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-trading-border font-mono">
          {!history?.items.length ? (
            <Empty columns={6} loaded={!!history} message="No trades yet." />
          ) : (
            history.items.map((trade) => (
              <tr key={trade.seq} data-seq={trade.seq} className={bodyRow}>
                <td className="py-3.5 text-gray-500 whitespace-nowrap">{dateTime(trade.executed_at)}</td>
                <td className="font-bold font-sans text-sm">{trade.symbol}</td>
                <td className={`font-bold ${sideColor(trade.side)}`}>{trade.side}</td>
                <td>{money(trade.price_cents)}</td>
                <td>{trade.quantity}</td>
                <td>{money(trade.value_cents)}</td>
              </tr>
            ))
          )}
        </tbody>
      </table>
      <LoadMore list="tradeHistory" />
    </>
  );
});
