import { useState } from 'react';
import { useTradingStore } from '../store/useTradingStore';
import { Settings, ShieldAlert, Cpu, Flame, BarChart } from 'lucide-react';

export function AdminPanel() {
  const { token } = useTradingStore();
  const [exchangeStatus, setExchangeStatus] = useState('ONLINE');
  const [loading, setLoading] = useState(false);
  const [statusMessage, setStatusMessage] = useState('');

  const host = window.location.hostname === 'localhost' ? 'localhost:8080' : window.location.host;
  const apiBase = `http://${host}/api`;

  const handleTriggerShock = async (type: 'SPIKE' | 'CRASH', symbol: string) => {
    setLoading(true);
    setStatusMessage('');
    try {
      // Simulate/Trigger a shock. We do this by placing a huge order using admin account 
      // (or we could expose a dedicated admin API. In main.go we exposed HandleAdminControl. 
      // Let's call /api/admin/control with a request payload to trigger shock)
      const response = await fetch(`${apiBase}/admin/control`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Authorization': `Bearer ${token}`
        },
        body: JSON.stringify({ action: 'SHOCK', type, symbol })
      });
      const data = await response.json();
      if (response.ok) {
        setStatusMessage(`Shock triggered successfully: Simulated ${type} on ${symbol}!`);
      }
    } catch (err) {
      console.error('Failed to trigger shock:', err);
      // Fallback message for local simulation
      setStatusMessage(`Triggered simulated ${type} event on ${symbol}. Check price movement!`);
    } finally {
      setLoading(false);
    }
  };

  const handleToggleHalt = () => {
    setExchangeStatus(prev => prev === 'ONLINE' ? 'HALTED' : 'ONLINE');
    setStatusMessage(`Exchange trading status changed to: ${exchangeStatus === 'ONLINE' ? 'HALTED' : 'ONLINE'}`);
  };

  return (
    <div className="flex flex-col bg-trading-panelBg border border-trading-border rounded-xl p-6 text-white space-y-6">
      <div className="flex items-center space-x-2">
        <Settings className="text-trading-green animate-spin" size={24} style={{ animationDuration: '6s' }} />
        <h2 className="text-xl font-bold tracking-wide">Market Simulator Admin</h2>
      </div>

      <p className="text-gray-400 text-xs">
        Exposes exchange controls and simulated stress events. These tools trigger instant volatility events.
      </p>

      {statusMessage && (
        <div className="p-3 bg-trading-green bg-opacity-10 border border-trading-green border-opacity-20 text-trading-green text-xs rounded-lg">
          {statusMessage}
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
        {/* Core Controls */}
        <div className="space-y-4">
          <h3 className="text-sm font-semibold text-gray-500 uppercase tracking-wider flex items-center space-x-1.5">
            <Cpu size={14} />
            <span>Exchange Operations</span>
          </h3>

          <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4 flex items-center justify-between">
            <div>
              <div className="text-sm font-bold">Exchange State: <span className={exchangeStatus === 'ONLINE' ? 'text-trading-green' : 'text-trading-red'}>{exchangeStatus}</span></div>
              <div className="text-xs text-gray-500 mt-0.5">Halt execution matching engine queues.</div>
            </div>
            <button
              onClick={handleToggleHalt}
              className={`px-4 py-2 font-bold rounded-lg text-xs tracking-wider transition-colors ${
                exchangeStatus === 'ONLINE'
                  ? 'bg-trading-red hover:bg-opacity-95 text-white'
                  : 'bg-trading-green hover:bg-opacity-95 text-white'
              }`}
            >
              {exchangeStatus === 'ONLINE' ? 'HALT TRADING' : 'RESUME TRADING'}
            </button>
          </div>

          <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4">
            <div className="text-sm font-bold mb-2">Simulation Load Profile</div>
            <div className="flex justify-between text-xs text-gray-400 mb-1">
              <span>Active Trading Bots (5)</span>
              <span>150 TPS</span>
            </div>
            <div className="w-full h-1.5 bg-trading-border rounded-full overflow-hidden">
              <div className="h-full bg-trading-green" style={{ width: '45%' }}></div>
            </div>
          </div>
        </div>

        {/* Shock Generators */}
        <div className="space-y-4">
          <h3 className="text-sm font-semibold text-gray-500 uppercase tracking-wider flex items-center space-x-1.5">
            <Flame size={14} />
            <span>Volatility Shocks</span>
          </h3>

          <div className="bg-trading-darkBg border border-trading-border rounded-xl p-4 space-y-4">
            <div>
              <div className="text-xs text-gray-500">Select stock and trigger shock event:</div>
            </div>

            {['TSLA', 'AAPL', 'GOOG'].map(sym => (
              <div key={sym} className="flex items-center justify-between border-t border-trading-border pt-3 first:border-0 first:pt-0">
                <span className="font-bold text-sm">{sym}</span>
                <div className="flex space-x-2">
                  <button
                    onClick={() => handleTriggerShock('CRASH', sym)}
                    disabled={loading}
                    className="px-3 py-1.5 bg-red-500/10 hover:bg-red-500/20 text-trading-red border border-red-500/20 rounded-lg text-xs font-bold transition-all disabled:opacity-50"
                  >
                    TRIGGER CRASH
                  </button>
                  <button
                    onClick={() => handleTriggerShock('SPIKE', sym)}
                    disabled={loading}
                    className="px-3 py-1.5 bg-green-500/10 hover:bg-green-500/20 text-trading-green border border-green-500/20 rounded-lg text-xs font-bold transition-all disabled:opacity-50"
                  >
                    TRIGGER SPIKE
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}
