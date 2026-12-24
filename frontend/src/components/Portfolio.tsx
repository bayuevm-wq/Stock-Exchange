import { useEffect, useState } from 'react';
import { request } from '../lib/api';
import { refreshAccount } from '../lib/data';
import { NO_DATA } from '../lib/format';
import { money } from '../lib/money';
import { availableCash, useTradingStore } from '../store/useTradingStore';
import { ShieldAlert, TrendingUp, TrendingDown, Trash2, Clock, CheckSquare } from 'lucide-react';

export function Portfolio() {
  const { token, balance, reserved, positions, openOrders, orderHistory } = useTradingStore();

  const [activeTab, setActiveTab] = useState<'positions' | 'orders' | 'history'>('positions');

  // Muat ulang berkala sebagai cadangan bila notifikasi terlewat.
  useEffect(() => {
    refreshAccount();
    const interval = setInterval(refreshAccount, 5000);
    return () => clearInterval(interval);
  }, [token]);

  // Cancel order handler
  const handleCancelOrder = async (symbol: string, orderID: string) => {
    const response = await request(`/orders/${symbol}/${orderID}`, { method: 'DELETE' });
    if (response?.ok) refreshAccount();
  };

  // Calculate totals; null selama datanya belum ada
  const marketValue = (pos: { cost_basis_cents: number; unrealized_pnl_cents: number }) =>
    pos.cost_basis_cents + pos.unrealized_pnl_cents;
  const sum = (value: (p: NonNullable<typeof positions>[number]) => number) =>
    positions && positions.reduce((total, p) => total + value(p), 0);

  // Posisi yang sudah habis terjual tidak ditampilkan, tetapi labanya tetap dijumlah.
  const held = positions && positions.filter(p => p.quantity > 0);
  const portfolioVal = sum(marketValue);
  const totalRealizedPnL = sum(p => p.realized_pnl_cents);
  const totalUnrealizedPnL = sum(p => p.unrealized_pnl_cents);
  const totalEquity = balance === null || portfolioVal === null ? null : balance + portfolioVal;
  const isPositive = totalUnrealizedPnL !== null && totalUnrealizedPnL >= 0;
  const signColor = (value: number | null) =>
    value === null ? 'text-gray-500' : value >= 0 ? 'text-trading-green' : 'text-trading-red';
  const count = (list: unknown[] | null) => (list ? ` (${list.length})` : '');
  const emptyText = (list: unknown[] | null, message: string) => (list ? message : NO_DATA);

  return (
    <div className="flex flex-col bg-trading-panelBg border border-trading-border rounded-xl p-6 text-white space-y-6">
      {/* Portfolio Header Cards */}
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
        {/* Net Equity */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Net Asset Value (Equity)</div>
          <div className="text-xl font-bold font-mono whitespace-nowrap text-white">
            {money(totalEquity)}
          </div>
        </div>

        {/* Available cash */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Available Cash</div>
          <div className="text-xl font-bold font-mono whitespace-nowrap text-white">
            {money(availableCash({ balance, reserved }))}
          </div>
        </div>

        {/* Cash locked by open buy orders */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Reserved Cash</div>
          <div className="text-xl font-bold font-mono whitespace-nowrap text-white">
            {money(reserved)}
          </div>
        </div>

        {/* Unrealized PnL */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Unrealized P&L</div>
          <div className={`text-xl font-bold font-mono whitespace-nowrap flex items-center ${signColor(totalUnrealizedPnL)}`}>
            {totalUnrealizedPnL !== null && (isPositive ? <TrendingUp size={20} className="mr-1.5" /> : <TrendingDown size={20} className="mr-1.5" />)}
            {money(totalUnrealizedPnL)}
          </div>
        </div>

        {/* Realized PnL */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Realized P&L</div>
          <div className={`text-xl font-bold font-mono whitespace-nowrap ${signColor(totalRealizedPnL)}`}>
            {money(totalRealizedPnL)}
          </div>
        </div>
      </div>

      {/* Tabs */}
      <div className="border-b border-trading-border flex space-x-6 text-sm font-semibold">
        <button
          onClick={() => setActiveTab('positions')}
          className={`pb-3 relative transition-colors ${
            activeTab === 'positions' ? 'text-white' : 'text-gray-500 hover:text-gray-300'
          }`}
        >
          <span>Open Positions{count(held)}</span>
          {activeTab === 'positions' && <div className="absolute bottom-0 inset-x-0 h-0.5 bg-trading-green"></div>}
        </button>

        <button
          onClick={() => setActiveTab('orders')}
          className={`pb-3 relative transition-colors ${
            activeTab === 'orders' ? 'text-white' : 'text-gray-500 hover:text-gray-300'
          }`}
        >
          <span>Open Orders{count(openOrders)}</span>
          {activeTab === 'orders' && <div className="absolute bottom-0 inset-x-0 h-0.5 bg-trading-green"></div>}
        </button>

        <button
          onClick={() => setActiveTab('history')}
          className={`pb-3 relative transition-colors ${
            activeTab === 'history' ? 'text-white' : 'text-gray-500 hover:text-gray-300'
          }`}
        >
          <span>Order History</span>
          {activeTab === 'history' && <div className="absolute bottom-0 inset-x-0 h-0.5 bg-trading-green"></div>}
        </button>
      </div>

      {/* Tab Panels */}
      <div className="overflow-x-auto min-h-[200px]">
        {activeTab === 'positions' && (
          <table className="w-full text-left text-xs border-collapse">
            <thead>
              <tr className="text-gray-500 font-semibold border-b border-trading-border pb-2.5">
                <th className="py-2.5">Symbol</th>
                <th>Quantity</th>
                <th>Locked</th>
                <th>Avg. Price</th>
                <th>Market Value</th>
                <th>Unrealized P&L</th>
                <th>Realized P&L</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-trading-border font-mono">
              {!held?.length ? (
                <tr>
                  <td colSpan={7} className="text-center py-8 text-gray-500 font-sans">
                    {emptyText(held, 'No active stock positions. Go place a trade to get started!')}
                  </td>
                </tr>
              ) : (
                held.map((pos) => {
                  // Server menyimpan total biaya; rata-ratanya hanya untuk ditampilkan.
                  const avgPrice = pos.quantity ? pos.cost_basis_cents / pos.quantity : 0;
                  const value = marketValue(pos);
                  const posPositive = pos.unrealized_pnl_cents >= 0;

                  return (
                    <tr key={pos.symbol} className="hover:bg-trading-darkBg hover:bg-opacity-25 transition-colors">
                      <td className="py-3.5 font-bold font-sans text-sm">{pos.symbol}</td>
                      <td>{pos.quantity}</td>
                      <td>{pos.reserved_quantity}</td>
                      <td>{money(avgPrice)}</td>
                      <td>{money(value)}</td>
                      <td className={posPositive ? 'text-trading-green' : 'text-trading-red'}>
                        {posPositive ? '+' : ''}{money(pos.unrealized_pnl_cents)}
                      </td>
                      <td className={pos.realized_pnl_cents >= 0 ? 'text-trading-green' : 'text-trading-red'}>
                        {money(pos.realized_pnl_cents)}
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        )}

        {activeTab === 'orders' && (
          <table className="w-full text-left text-xs border-collapse">
            <thead>
              <tr className="text-gray-500 font-semibold border-b border-trading-border pb-2.5">
                <th className="py-2.5">Symbol</th>
                <th>Side</th>
                <th>Type</th>
                <th>Price</th>
                <th>Size (Shares)</th>
                <th>Filled</th>
                <th>Status</th>
                <th className="text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-trading-border font-mono">
              {!openOrders?.length ? (
                <tr>
                  <td colSpan={8} className="text-center py-8 text-gray-500 font-sans">
                    {emptyText(openOrders, 'No active working limit or stop orders.')}
                  </td>
                </tr>
              ) : (
                openOrders.map((order) => (
                  <tr key={order.id} className="hover:bg-trading-darkBg hover:bg-opacity-25 transition-colors">
                    <td className="py-3.5 font-bold font-sans text-sm">{order.symbol}</td>
                    <td className={`font-bold ${order.side === 'BUY' ? 'text-trading-green' : 'text-trading-red'}`}>
                      {order.side}
                    </td>
                    <td>{order.type}</td>
                    <td>{order.type === 'MARKET' ? 'MARKET' : money(order.price_cents)}</td>
                    <td>{order.quantity}</td>
                    <td>{order.filled_quantity}</td>
                    <td className="flex items-center space-x-1 mt-3">
                      <Clock size={12} className="text-yellow-500 shrink-0" />
                      <span className="text-[10px] uppercase font-bold text-yellow-500 font-sans">
                        {order.status}
                      </span>
                    </td>
                    <td className="text-right">
                      <button
                        onClick={() => handleCancelOrder(order.symbol, order.id)}
                        className="p-1.5 text-gray-500 hover:text-trading-red hover:bg-trading-red/10 rounded-lg transition-colors inline-block"
                        title="Cancel Order"
                      >
                        <Trash2 size={14} />
                      </button>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        )}

        {activeTab === 'history' && (
          <table className="w-full text-left text-xs border-collapse">
            <thead>
              <tr className="text-gray-500 font-semibold border-b border-trading-border pb-2.5">
                <th className="py-2.5">Symbol</th>
                <th>Side</th>
                <th>Type</th>
                <th>Price</th>
                <th>Size (Shares)</th>
                <th>Filled</th>
                <th>Status</th>
                <th>Execution Time</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-trading-border font-mono">
              {!orderHistory?.length ? (
                <tr>
                  <td colSpan={8} className="text-center py-8 text-gray-500 font-sans">
                    {emptyText(orderHistory, 'No completed order history.')}
                  </td>
                </tr>
              ) : (
                orderHistory.map((order, idx) => (
                  <tr key={idx} className="hover:bg-trading-darkBg hover:bg-opacity-25 transition-colors">
                    <td className="py-3.5 font-bold font-sans text-sm">{order.symbol}</td>
                    <td className={`font-bold ${order.side === 'BUY' ? 'text-trading-green' : 'text-trading-red'}`}>
                      {order.side}
                    </td>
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
                    <td className="text-gray-500">
                      {new Date(order.created_at).toLocaleTimeString()}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
