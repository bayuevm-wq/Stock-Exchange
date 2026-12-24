import { useCallback, useEffect, useState } from 'react';
import { getJSON } from '../lib/api';
import type { LeaderboardEntry } from '../store/useTradingStore';
import { NO_DATA } from '../lib/format';
import { useTradingStore } from '../store/useTradingStore';
import { Trophy, RefreshCw, Star } from 'lucide-react';

export function Leaderboard() {
  const { leaderboard, setLeaderboard } = useTradingStore();
  const [loading, setLoading] = useState(false);

  const load = useCallback(async () => {
    const data = await getJSON<LeaderboardEntry[]>('/leaderboard');
    if (data) setLeaderboard(data);
  }, [setLeaderboard]);

  const refresh = () => {
    setLoading(true);
    void load().finally(() => setLoading(false));
  };

  useEffect(() => {
    void load();
    const interval = setInterval(load, 10000); // refresh every 10s
    return () => clearInterval(interval);
  }, [load]);

  return (
    <div className="flex flex-col bg-trading-panelBg border border-trading-border rounded-xl p-6 text-white space-y-4">
      <div className="flex items-center justify-between">
        <div className="flex items-center space-x-2">
          <Trophy className="text-yellow-500 animate-bounce" size={24} />
          <h2 className="text-xl font-bold tracking-wide">Global Trader Leaderboard</h2>
        </div>
        <button
          onClick={refresh}
          disabled={loading}
          className="p-2 bg-trading-darkBg hover:bg-trading-border rounded-lg text-gray-400 hover:text-white transition-colors"
        >
          <RefreshCw size={14} className={loading ? 'animate-spin' : ''} />
        </button>
      </div>

      <p className="text-gray-400 text-xs">
        Rankings are updated in real-time based on Net Asset Value (Cash Balance + Open Position Value).
      </p>

      <div className="overflow-x-auto min-h-[300px]">
        <table className="w-full text-left text-xs border-collapse">
          <thead>
            <tr className="text-gray-500 font-semibold border-b border-trading-border pb-2">
              <th className="py-3 pl-4">Rank</th>
              <th>Trader</th>
              <th>Total Equity</th>
              <th>Available Cash</th>
              <th>Realized P&L</th>
              <th className="text-right pr-4">Unrealized P&L</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-trading-border font-mono">
            {!leaderboard?.length ? (
              <tr>
                <td colSpan={6} className="text-center py-12 text-gray-500 font-sans">
                  {leaderboard ? 'No active rankings. Connect users and place trades to qualify!' : NO_DATA}
                </td>
              </tr>
            ) : (
              leaderboard.slice(0, 15).map((entry, index) => {
                const isTopThree = index < 3;
                const medalColors = ['text-yellow-500', 'text-gray-400', 'text-amber-600'];
                const isBot = entry.username.startsWith('sim_bot_') || entry.username === 'admin';

                return (
                  <tr 
                    key={index} 
                    className={`hover:bg-trading-darkBg hover:bg-opacity-25 transition-colors ${
                      isBot ? 'opacity-70 bg-trading-darkBg/10' : ''
                    }`}
                  >
                    <td className="py-3.5 pl-4 font-bold">
                      {isTopThree ? (
                        <div className="flex items-center space-x-1">
                          <Star size={14} className={`${medalColors[index]} fill-current`} />
                          <span className={medalColors[index]}>{index + 1}</span>
                        </div>
                      ) : (
                        <span className="text-gray-500 pl-4">{index + 1}</span>
                      )}
                    </td>
                    <td className="font-bold font-sans text-sm flex items-center space-x-2 py-3.5">
                      <span>{entry.username}</span>
                      {isBot && (
                        <span className="text-[9px] bg-trading-border text-gray-400 px-1.5 py-0.5 rounded font-sans font-bold">
                          BOT
                        </span>
                      )}
                    </td>
                    <td className="text-white font-bold">
                      ${entry.total_equity.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
                    </td>
                    <td className="text-gray-400">
                      ${entry.balance.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}
                    </td>
                    <td className={entry.realized_pnl >= 0 ? 'text-trading-green' : 'text-trading-red'}>
                      ${entry.realized_pnl.toFixed(2)}
                    </td>
                    <td className={`text-right pr-4 ${entry.unrealized_pnl >= 0 ? 'text-trading-green' : 'text-trading-red'}`}>
                      ${entry.unrealized_pnl.toFixed(2)}
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
