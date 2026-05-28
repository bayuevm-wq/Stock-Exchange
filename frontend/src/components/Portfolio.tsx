import { useEffect, useState } from 'react';
import { useTradingStore } from '../store/useTradingStore';
import { ShieldAlert, TrendingUp, TrendingDown, Trash2, Clock, CheckSquare } from 'lucide-react';

export function Portfolio() {
  const { 
    token, 
    user, 
    setUser, 
    positions, 
    setPositions, 
    openOrders, 
    setOpenOrders, 
    orderHistory, 
    setOrderHistory,
    selectedSymbol
  } = useTradingStore();

  const [activeTab, setActiveTab] = useState<'positions' | 'orders' | 'history'>('positions');
  const [loading, setLoading] = useState(false);

  const host = window.location.hostname === 'localhost' ? 'localhost:8080' : window.location.host;
  const apiBase = `http://${host}/api`;

  // Fetch portfolio balance and positions
  const fetchPortfolio = async () => {
    if (!token) return;
    try {
      const response = await fetch(`${apiBase}/portfolio`, {
        headers: { 'Authorization': `Bearer ${token}` }
      });
      const data = await response.json();
      if (response.ok) {
        setPositions(data.positions || []);
        if (user) {
          setUser({ ...user, balance: data.balance });
        }
      }
    } catch (err) {
      console.error('Failed to fetch portfolio:', err);
    }
  };

  // Fetch open orders
  const fetchOpenOrders = async () => {
    if (!token) return;
    try {
      const response = await fetch(`${apiBase}/orders/open`, {
        headers: { 'Authorization': `Bearer ${token}` }
      });
      const data = await response.json();
      if (response.ok && Array.isArray(data)) {
        setOpenOrders(data);
      }
    } catch (err) {
      console.error('Failed to fetch open orders:', err);
    }
  };

  // Fetch order history
  const fetchOrderHistory = async () => {
    if (!token) return;
    try {
      const response = await fetch(`${apiBase}/orders/history`, {
        headers: { 'Authorization': `Bearer ${token}` }
      });
      const data = await response.json();
      if (response.ok && Array.isArray(data)) {
        setOrderHistory(data);
      }
    } catch (err) {
      console.error('Failed to fetch order history:', err);
    }
  };

  // Run periodic sync (every 5 seconds)
  useEffect(() => {
    if (!token) return;
    fetchPortfolio();
    fetchOpenOrders();
    fetchOrderHistory();

    const interval = setInterval(() => {
      fetchPortfolio();
      fetchOpenOrders();
    }, 5000);

    return () => clearInterval(interval);
  }, [token, selectedSymbol]);

  // Cancel order handler
  const handleCancelOrder = async (symbol: string, orderID: string) => {
    if (!token) return;
    try {
      const response = await fetch(`${apiBase}/orders/${symbol}/${orderID}`, {
        method: 'DELETE',
        headers: { 'Authorization': `Bearer ${token}` }
      });
      if (response.ok) {
        // Remove from local open orders list
        setOpenOrders(openOrders.filter(o => o.id !== orderID));
        fetchPortfolio(); // Sync balance
      }
    } catch (err) {
      console.error('Failed to cancel order:', err);
    }
  };

  if (!token) {
    return (
      <div className="flex flex-col items-center justify-center p-8 bg-trading-panelBg border border-trading-border rounded-xl text-gray-500 h-[300px]">
        <ShieldAlert size={48} className="text-gray-600 mb-4 animate-bounce" />
        <div className="font-semibold text-lg text-white mb-1">Trading Account Offline</div>
        <div className="text-sm max-w-xs text-center">
          Connect your account to view your portfolio balances, stock positions, and active orders.
        </div>
      </div>
    );
  }

  // Calculate totals
  const cash = user?.balance || 0.0;
  let portfolioVal = 0.0;
  let totalRealizedPnL = 0.0;
  let totalUnrealizedPnL = 0.0;

  positions.forEach(pos => {
    // If we have a fallback ticker price, use it; otherwise avg cost
    const marketValue = pos.quantity * (pos.average_entry_price + pos.unrealized_pnl / (pos.quantity || 1));
    portfolioVal += marketValue;
    totalRealizedPnL += pos.realized_pnl;
    totalUnrealizedPnL += pos.unrealized_pnl;
  });

  const totalEquity = cash + portfolioVal;
  const isPositive = totalUnrealizedPnL >= 0;

  return (
    <div className="flex flex-col bg-trading-panelBg border border-trading-border rounded-xl p-6 text-white space-y-6">
      {/* Portfolio Header Cards */}
      <div className="grid grid-cols-1 md:grid-cols-4 gap-4">
        {/* Net Equity */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Net Asset Value (Equity)</div>
          <div className="text-2xl font-bold font-mono text-white">
            ${totalEquity.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
          </div>
        </div>

        {/* Available cash */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Available Cash</div>
          <div className="text-2xl font-bold font-mono text-white">
            ${cash.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
          </div>
        </div>

        {/* Unrealized PnL */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Unrealized P&L</div>
          <div className={`text-2xl font-bold font-mono flex items-center ${isPositive ? 'text-trading-green' : 'text-trading-red'}`}>
            {isPositive ? <TrendingUp size={20} className="mr-1.5" /> : <TrendingDown size={20} className="mr-1.5" />}
            ${Math.abs(totalUnrealizedPnL).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
          </div>
        </div>

        {/* Realized PnL */}
        <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
          <div className="text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">Realized P&L</div>
          <div className={`text-2xl font-bold font-mono ${totalRealizedPnL >= 0 ? 'text-trading-green' : 'text-trading-red'}`}>
            ${totalRealizedPnL.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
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
          <span>Open Positions ({positions.length})</span>
          {activeTab === 'positions' && <div className="absolute bottom-0 inset-x-0 h-0.5 bg-trading-green"></div>}
        </button>

        <button
          onClick={() => setActiveTab('orders')}
          className={`pb-3 relative transition-colors ${
            activeTab === 'orders' ? 'text-white' : 'text-gray-500 hover:text-gray-300'
          }`}
        >
          <span>Open Orders ({openOrders.length})</span>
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
                <th>Avg. Price</th>
                <th>Market Value</th>
                <th>Unrealized P&L</th>
                <th>Realized P&L</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-trading-border font-mono">
              {positions.length === 0 ? (
                <tr>
                  <td colSpan={6} className="text-center py-8 text-gray-500 font-sans">
                    No active stock positions. Go place a trade to get started!
                  </td>
                </tr>
              ) : (
                positions.map((pos, idx) => {
                  const avgPrice = pos.average_entry_price;
                  const value = pos.quantity * (avgPrice + pos.unrealized_pnl / (pos.quantity || 1));
                  const posPositive = pos.unrealized_pnl >= 0;

                  return (
                    <tr key={idx} className="hover:bg-trading-darkBg hover:bg-opacity-25 transition-colors">
                      <td className="py-3.5 font-bold font-sans text-sm">{pos.symbol}</td>
                      <td>{pos.quantity.toFixed(1)}</td>
                      <td>${avgPrice.toFixed(2)}</td>
                      <td>${value.toFixed(2)}</td>
                      <td className={posPositive ? 'text-trading-green' : 'text-trading-red'}>
                        {posPositive ? '+' : ''}${pos.unrealized_pnl.toFixed(2)}
                      </td>
                      <td className={pos.realized_pnl >= 0 ? 'text-trading-green' : 'text-trading-red'}>
                        ${pos.realized_pnl.toFixed(2)}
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
              {openOrders.length === 0 ? (
                <tr>
                  <td colSpan={8} className="text-center py-8 text-gray-500 font-sans">
                    No active working limit or stop orders.
                  </td>
                </tr>
              ) : (
                openOrders.map((order, idx) => (
                  <tr key={idx} className="hover:bg-trading-darkBg hover:bg-opacity-25 transition-colors">
                    <td className="py-3.5 font-bold font-sans text-sm">{order.symbol}</td>
                    <td className={`font-bold ${order.side === 'BUY' ? 'text-trading-green' : 'text-trading-red'}`}>
                      {order.side}
                    </td>
                    <td>{order.type}</td>
                    <td>{order.type === 'MARKET' ? 'MARKET' : `$${order.price.toFixed(2)}`}</td>
                    <td>{order.quantity.toFixed(1)}</td>
                    <td>{order.filled_quantity.toFixed(1)}</td>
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
              {orderHistory.length === 0 ? (
                <tr>
                  <td colSpan={8} className="text-center py-8 text-gray-500 font-sans">
                    No completed order history.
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
                    <td>{order.type === 'MARKET' ? 'MARKET' : `$${order.price.toFixed(2)}`}</td>
                    <td>{order.quantity.toFixed(1)}</td>
                    <td>{order.filled_quantity.toFixed(1)}</td>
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
