import React, { useState, useEffect } from 'react';
import { useTradingStore } from '../store/useTradingStore';
import { ArrowRightLeft, ShieldAlert, CheckCircle } from 'lucide-react';

export function TradeForm() {
  const { selectedSymbol, user, positions, token, setUser, addOpenOrder } = useTradingStore();

  const [side, setSide] = useState<'BUY' | 'SELL'>('BUY');
  const [type, setType] = useState<'LIMIT' | 'MARKET' | 'STOP'>('LIMIT');
  const [price, setPrice] = useState('175.00');
  const [quantity, setQuantity] = useState('10');
  const [stopPrice, setStopPrice] = useState('174.00');
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [loading, setLoading] = useState(false);

  const host = window.location.hostname === 'localhost' ? 'localhost:8080' : window.location.host;
  const apiBase = `http://${host}/api`;

  // Get current user cash balance
  const cashBalance = user?.balance || 0.0;

  // Get current stock position
  const activePosition = positions.find(p => p.symbol === selectedSymbol);
  const positionQty = activePosition?.quantity || 0.0;

  // Event listener to prefill trade price from OrderBook click
  useEffect(() => {
    const handlePrefill = (e: Event) => {
      const customEvent = e as CustomEvent;
      if (customEvent.detail && typeof customEvent.detail.price === 'number') {
        setPrice(customEvent.detail.price.toFixed(2));
      }
    };
    window.addEventListener('prefill-trade-price', handlePrefill);
    return () => window.removeEventListener('prefill-trade-price', handlePrefill);
  }, []);

  // Recalculate default price when symbol changes
  useEffect(() => {
    const defaultPrices: Record<string, string> = {
      AAPL: '175.00',
      MSFT: '415.00',
      GOOG: '170.00',
      AMZN: '180.00',
      TSLA: '175.00'
    };
    setPrice(defaultPrices[selectedSymbol] || '100.00');
  }, [selectedSymbol]);

  // Handle Percentage Sliders click
  const handlePercentClick = (percent: number) => {
    const numericPrice = parseFloat(price) || 100.0;
    if (side === 'BUY') {
      // Size = (Balance * %) / Price
      if (cashBalance > 0) {
        const targetQty = (cashBalance * (percent / 100)) / numericPrice;
        setQuantity(targetQty.toFixed(1));
      }
    } else {
      // Size = Position * %
      if (positionQty > 0) {
        const targetQty = positionQty * (percent / 100);
        setQuantity(targetQty.toFixed(1));
      }
    }
  };

  const handleOrderSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setSuccess('');
    setLoading(true);

    if (!token) {
      setError('Please log in to trade.');
      setLoading(false);
      return;
    }

    const orderPrice = type === 'MARKET' ? 0 : parseFloat(price);
    const orderQty = parseFloat(quantity);
    const orderStop = type === 'STOP' ? parseFloat(stopPrice) : 0;

    if (isNaN(orderQty) || orderQty <= 0) {
      setError('Invalid quantity. Enter a positive number.');
      setLoading(false);
      return;
    }
    if (type !== 'MARKET' && (isNaN(orderPrice) || orderPrice <= 0)) {
      setError('Invalid price. Enter a positive price.');
      setLoading(false);
      return;
    }
    if (type === 'STOP' && (isNaN(orderStop) || orderStop <= 0)) {
      setError('Invalid stop price. Enter a positive price.');
      setLoading(false);
      return;
    }

    // Client-side risk checks
    if (side === 'BUY') {
      const estimatedCost = (type === 'MARKET' ? orderPrice || 175.0 : orderPrice) * orderQty;
      if (cashBalance < estimatedCost) {
        setError(`Insufficient cash balance ($${cashBalance.toFixed(2)}). Estimated cost: $${estimatedCost.toFixed(2)}`);
        setLoading(false);
        return;
      }
    } else {
      if (positionQty < orderQty) {
        setError(`Insufficient position quantity. You own ${positionQty.toFixed(1)} shares, but want to sell ${orderQty.toFixed(1)}.`);
        setLoading(false);
        return;
      }
    }

    try {
      const response = await fetch(`${apiBase}/orders`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Authorization': `Bearer ${token}`
        },
        body: JSON.stringify({
          symbol: selectedSymbol,
          side: side,
          type: type,
          price: orderPrice,
          quantity: orderQty,
          stop_price: orderStop
        })
      });

      const data = await response.json();
      if (!response.ok) {
        throw new Error(data.error || 'Failed to place order');
      }

      // Add to store (optimistic update or direct push)
      addOpenOrder(data);

      setSuccess(`Order submitted: ${side} ${quantity} ${selectedSymbol} @ ${type === 'MARKET' ? 'MARKET' : '$' + price}`);
      
      // Update local cash balance since order cash might be locked (simulated)
      if (side === 'BUY' && user) {
        const cost = (type === 'MARKET' ? parseFloat(price) : orderPrice) * orderQty;
        setUser({ ...user, balance: Math.max(0, user.balance - cost) });
      }

      // Reset qty
      setQuantity('10');
    } catch (err: any) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  };

  const estimatedTotal = (parseFloat(price) || 0) * (parseFloat(quantity) || 0);

  return (
    <div className="flex flex-col bg-trading-panelBg border border-trading-border rounded-xl p-4 text-white">
      {/* Side selection (BUY / SELL) */}
      <div className="grid grid-cols-2 gap-2 mb-4 bg-trading-darkBg rounded-lg p-1">
        <button
          onClick={() => { setSide('BUY'); setError(''); setSuccess(''); }}
          className={`py-2 rounded-md font-bold text-sm tracking-wide transition-all ${
            side === 'BUY'
              ? 'bg-trading-green text-white shadow-md shadow-trading-green/20'
              : 'text-gray-500 hover:text-gray-300'
          }`}
        >
          BUY
        </button>
        <button
          onClick={() => { setSide('SELL'); setError(''); setSuccess(''); }}
          className={`py-2 rounded-md font-bold text-sm tracking-wide transition-all ${
            side === 'SELL'
              ? 'bg-trading-red text-white shadow-md shadow-trading-red/20'
              : 'text-gray-500 hover:text-gray-300'
          }`}
        >
          SELL
        </button>
      </div>

      {/* Order Type Tabs */}
      <div className="flex justify-between border-b border-trading-border pb-3 mb-4 text-xs font-semibold">
        {['LIMIT', 'MARKET', 'STOP'].map(t => (
          <button
            key={t}
            onClick={() => setType(t as any)}
            className={`px-3 py-1.5 rounded-lg transition-colors ${
              type === t ? 'bg-trading-darkBg text-white' : 'text-gray-500 hover:text-gray-300'
            }`}
          >
            {t}
          </button>
        ))}
      </div>

      {error && (
        <div className="flex items-start space-x-1.5 p-3 mb-4 bg-red-500 bg-opacity-10 border border-red-500 border-opacity-20 text-red-400 text-xs rounded-lg">
          <ShieldAlert size={14} className="mt-0.5 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {success && (
        <div className="flex items-start space-x-1.5 p-3 mb-4 bg-green-500 bg-opacity-10 border border-green-500 border-opacity-20 text-trading-green text-xs rounded-lg">
          <CheckCircle size={14} className="mt-0.5 shrink-0" />
          <span>{success}</span>
        </div>
      )}

      <form onSubmit={handleOrderSubmit} className="space-y-4">
        {/* Price Input (Hidden for Market orders) */}
        {type !== 'MARKET' && (
          <div>
            <label className="block text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">
              Price (USD)
            </label>
            <div className="relative">
              <input
                type="number"
                step="0.01"
                value={price}
                onChange={(e) => setPrice(e.target.value)}
                className="w-full pl-4 pr-12 py-2.5 bg-trading-darkBg border border-trading-border rounded-lg text-sm focus:outline-none focus:border-trading-green font-mono text-white"
                required
              />
              <span className="absolute inset-y-0 right-0 flex items-center pr-3.5 text-xs text-gray-500 font-semibold font-mono">
                USD
              </span>
            </div>
          </div>
        )}

        {/* Stop Price Input (Only for Stop orders) */}
        {type === 'STOP' && (
          <div>
            <label className="block text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">
              Stop Activation Price (USD)
            </label>
            <div className="relative">
              <input
                type="number"
                step="0.01"
                value={stopPrice}
                onChange={(e) => setStopPrice(e.target.value)}
                className="w-full pl-4 pr-12 py-2.5 bg-trading-darkBg border border-trading-border rounded-lg text-sm focus:outline-none focus:border-trading-green font-mono text-white"
                required
              />
              <span className="absolute inset-y-0 right-0 flex items-center pr-3.5 text-xs text-gray-500 font-semibold font-mono">
                USD
              </span>
            </div>
          </div>
        )}

        {/* Quantity Input */}
        <div>
          <label className="block text-[10px] font-semibold text-gray-500 uppercase tracking-wider mb-1.5">
            Quantity
          </label>
          <div className="relative">
            <input
              type="number"
              step="0.1"
              value={quantity}
              onChange={(e) => setQuantity(e.target.value)}
              className="w-full pl-4 pr-16 py-2.5 bg-trading-darkBg border border-trading-border rounded-lg text-sm focus:outline-none focus:border-trading-green font-mono text-white"
              required
            />
            <span className="absolute inset-y-0 right-0 flex items-center pr-3.5 text-xs text-gray-500 font-semibold uppercase">
              Shares
            </span>
          </div>
        </div>

        {/* Percentage sizing buttons */}
        <div className="grid grid-cols-4 gap-1.5">
          {[25, 50, 75, 100].map(pct => (
            <button
              key={pct}
              type="button"
              onClick={() => handlePercentClick(pct)}
              className="py-1.5 bg-trading-darkBg hover:bg-trading-border text-gray-400 hover:text-white rounded text-[10px] font-bold border border-trading-border transition-colors"
            >
              {pct}%
            </button>
          ))}
        </div>

        {/* Balances summary */}
        <div className="border-t border-trading-border pt-3 space-y-2 text-xs">
          <div className="flex justify-between text-gray-500">
            <span>Available Balance:</span>
            <span className="font-semibold text-white font-mono">
              ${cashBalance.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
            </span>
          </div>
          <div className="flex justify-between text-gray-500">
            <span>Owned {selectedSymbol}:</span>
            <span className="font-semibold text-white font-mono">
              {positionQty.toFixed(1)} Shares
            </span>
          </div>
          {type !== 'MARKET' && (
            <div className="flex justify-between text-gray-500 font-medium">
              <span>Estimated Cost:</span>
              <span className="font-semibold text-trading-green font-mono">
                ${estimatedTotal.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
              </span>
            </div>
          )}
        </div>

        {/* Submit button */}
        <button
          type="submit"
          disabled={loading}
          className={`w-full py-3.5 rounded-xl font-bold text-sm tracking-wide transition-all shadow-lg flex items-center justify-center space-x-2 disabled:opacity-50 disabled:cursor-not-allowed ${
            side === 'BUY'
              ? 'bg-trading-green hover:bg-opacity-95 shadow-trading-green/20 text-white'
              : 'bg-trading-red hover:bg-opacity-95 shadow-trading-red/20 text-white'
          }`}
        >
          <ArrowRightLeft size={16} />
          <span>
            {loading 
              ? 'Executing...' 
              : `${side === 'BUY' ? 'Buy' : 'Sell'} ${selectedSymbol}`}
          </span>
        </button>
      </form>
    </div>
  );
}
