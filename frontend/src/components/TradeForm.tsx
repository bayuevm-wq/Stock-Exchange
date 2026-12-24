import { useState, useEffect } from 'react';
import type { FormEvent } from 'react';
import { UNREACHABLE, request } from '../lib/api';
import { refreshAccount } from '../lib/data';
import { NO_DATA } from '../lib/format';
import { centsToInput, marketBuyLimit, money, parseCents, parseShares, sharesAffordable, sharesOwned } from '../lib/money';
import { availableCash, useTradingStore } from '../store/useTradingStore';
import { ArrowRightLeft, ShieldAlert, CheckCircle } from 'lucide-react';

export function TradeForm() {
  const { selectedSymbol, balance, reserved, positions, orderBook } = useTradingStore();
  const available = availableCash({ balance, reserved });

  const [side, setSide] = useState<'BUY' | 'SELL'>('BUY');
  const [type, setType] = useState<'LIMIT' | 'MARKET' | 'STOP'>('LIMIT');
  // Harga yang diisi milik satu saham; pindah saham mengosongkannya.
  const [prices, setPrices] = useState({ symbol: selectedSymbol, price: '', stop: '' });
  const [quantity, setQuantity] = useState('10');
  const { price, stop: stopPrice } = prices.symbol === selectedSymbol ? prices : { price: '', stop: '' };
  const setPrice = (value: string) => setPrices({ symbol: selectedSymbol, price: value, stop: stopPrice });
  const setStopPrice = (value: string) => setPrices({ symbol: selectedSymbol, price, stop: value });
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [loading, setLoading] = useState(false);

  // Data yang belum ada bernilai null, bukan nol.
  const position = positions?.find(p => p.symbol === selectedSymbol);
  const lockedQty = positions && (position?.reserved_quantity ?? 0);
  // Lembar yang bisa dijual: milik sendiri dikurangi yang terkunci.
  const sellableQty = positions && (position ? position.quantity - position.reserved_quantity : 0);
  const bestOpposite = (side === 'BUY' ? orderBook?.asks : orderBook?.bids)?.[0]?.price_cents;
  // Harga untuk memperkirakan biaya: isian pengguna, atau untuk MARKET harga
  // terbaik. Beli MARKET mengunci batas 5% di atasnya.
  const marketPrice = bestOpposite === undefined ? null : side === 'BUY' ? marketBuyLimit(bestOpposite) : bestOpposite;
  const referencePrice = type === 'MARKET' ? marketPrice : parseCents(price) || null;

  // Event listener to prefill trade price from OrderBook click
  useEffect(() => {
    const handlePrefill = (e: Event) => {
      const customEvent = e as CustomEvent;
      if (customEvent.detail && typeof customEvent.detail.price_cents === 'number') {
        const value = centsToInput(customEvent.detail.price_cents);
        const symbol = useTradingStore.getState().selectedSymbol;
        setPrices(p => ({ symbol, price: value, stop: p.symbol === symbol ? p.stop : '' }));
      }
    };
    window.addEventListener('prefill-trade-price', handlePrefill);
    return () => window.removeEventListener('prefill-trade-price', handlePrefill);
  }, []);

  // Handle Percentage Sliders click
  const handlePercentClick = (percent: number) => {
    if (side === 'BUY') {
      // Size = (Available * %) / Price
      if (available && referencePrice) {
        setQuantity(String(sharesAffordable(available, percent, referencePrice)));
      }
    } else if (sellableQty) {
      // Size = Sellable * %
      setQuantity(String(sharesOwned(sellableQty, percent)));
    }
  };

  const handleOrderSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    setSuccess('');
    setLoading(true);

    const orderPrice = type === 'MARKET' ? 0 : parseCents(price);
    const orderQty = parseShares(quantity);
    const orderStop = type === 'STOP' ? parseCents(stopPrice) : 0;

    if (orderQty === null) {
      setError('Invalid quantity. Enter a whole number of shares.');
      setLoading(false);
      return;
    }
    if (orderPrice === null || (type !== 'MARKET' && orderPrice === 0)) {
      setError('Invalid price. Use at most two decimals.');
      setLoading(false);
      return;
    }
    if (orderStop === null || (type === 'STOP' && orderStop === 0)) {
      setError('Invalid stop price. Use at most two decimals.');
      setLoading(false);
      return;
    }

    // Client-side risk checks, hanya bila datanya sudah ada; server tetap memeriksa.
    if (side === 'BUY') {
      const estimate = referencePrice === null ? null : referencePrice * orderQty;
      if (estimate !== null && available !== null && available < estimate) {
        setError(`Insufficient available cash (${money(available)}). Estimated cost: ${money(estimate)}`);
        setLoading(false);
        return;
      }
    } else if (sellableQty !== null && sellableQty < orderQty) {
      setError(`Insufficient position quantity. You can sell ${sellableQty} shares, but want to sell ${orderQty}.`);
      setLoading(false);
      return;
    }

    const response = await request('/orders', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        symbol: selectedSymbol,
        side: side,
        type: type,
        price_cents: orderPrice,
        quantity: orderQty,
        stop_price_cents: orderStop
      })
    });
    const data = await response?.json().catch(() => null);
    setLoading(false);

    if (!response?.ok) {
      setError(data?.error ?? UNREACHABLE);
      return;
    }
    setSuccess(`Order submitted: ${side} ${quantity} ${selectedSymbol} @ ${type === 'MARKET' ? 'MARKET' : '$' + price}`);
    // Saldo dan daftar order diambil dari server, tidak dihitung sendiri.
    refreshAccount();
    // Reset qty
    setQuantity('10');
  };

  const estimatedTotal = referencePrice === null || parseShares(quantity) === null ? null : referencePrice * parseShares(quantity)!;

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
        {(['LIMIT', 'MARKET', 'STOP'] as const).map(t => (
          <button
            key={t}
            onClick={() => setType(t)}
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
              step="1"
              min="1"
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
              {money(available)}
            </span>
          </div>
          <div className="flex justify-between text-gray-500">
            <span>Reserved in Orders:</span>
            <span className="font-semibold text-white font-mono">
              {money(reserved)}
            </span>
          </div>
          <div className="flex justify-between text-gray-500">
            <span>Sellable {selectedSymbol}:</span>
            <span className="font-semibold text-white font-mono">
              {sellableQty === null ? NO_DATA : `${sellableQty} Shares`}
            </span>
          </div>
          <div className="flex justify-between text-gray-500">
            <span>Locked {selectedSymbol}:</span>
            <span className="font-semibold text-white font-mono">
              {lockedQty === null ? NO_DATA : `${lockedQty} Shares`}
            </span>
          </div>
          {type !== 'MARKET' && (
            <div className="flex justify-between text-gray-500 font-medium">
              <span>Estimated Cost:</span>
              <span className="font-semibold text-trading-green font-mono">
                {money(estimatedTotal)}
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
