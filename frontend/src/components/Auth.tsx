import { useState } from 'react';
import type { FormEvent } from 'react';
import { useTradingStore } from '../store/useTradingStore';
import { UNREACHABLE, request } from '../lib/api';
import { Lock, User as UserIcon, Wallet } from 'lucide-react';

export function Auth() {
  const login = useTradingStore((s) => s.login);
  const [isRegistering, setIsRegistering] = useState(false);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  
  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    setLoading(true);

    const response = await request(isRegistering ? '/register' : '/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password })
    });
    const data = await response?.json().catch(() => null);
    setLoading(false);

    if (!response?.ok || !data) {
      setError(data?.error ?? UNREACHABLE);
    } else if (isRegistering) {
      // Automatically switch to login after registration
      setIsRegistering(false);
      setError('Account created successfully! Please log in.');
    } else {
      login(data.token, data.user);
    }
  };

  return (
    <div className="flex items-center justify-center min-h-[80vh] px-4">
      <div className="w-full max-w-md p-8 rounded-2xl bg-trading-panelBg border border-trading-border shadow-2xl backdrop-blur-md bg-opacity-95">
        <div className="flex flex-col items-center mb-8">
          <div className="flex items-center space-x-2 text-trading-green mb-3">
            <Wallet size={36} className="animate-pulse" />
            <span className="text-2xl font-black tracking-tighter text-white">AG<span className="text-trading-green">EX</span></span>
          </div>
          <h2 className="text-2xl font-bold text-white tracking-wide">
            {isRegistering ? 'Create Trading Account' : 'Welcome back, Trader'}
          </h2>
          <p className="text-gray-400 text-sm mt-1 text-center">
            {isRegistering 
              ? 'Join the high-frequency paper-trading simulation platform' 
              : 'Access the real-time order books and portfolio gateway'}
          </p>
        </div>

        {error && (
          <div className="p-3 mb-6 bg-red-500 bg-opacity-10 border border-red-500 border-opacity-20 text-red-400 text-sm rounded-lg">
            {error}
          </div>
        )}

        <form onSubmit={handleSubmit} className="space-y-6">
          <div>
            <label className="block text-xs font-semibold text-gray-400 uppercase tracking-wider mb-2">
              Username
            </label>
            <div className="relative">
              <span className="absolute inset-y-0 left-0 flex items-center pl-3.5 text-gray-500">
                <UserIcon size={18} />
              </span>
              <input
                type="text"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="Enter username"
                className="w-full pl-10 pr-4 py-3 bg-trading-darkBg border border-trading-border rounded-xl text-white placeholder-gray-500 focus:outline-none focus:border-trading-green"
                required
              />
            </div>
          </div>

          <div>
            <div className="flex justify-between items-center mb-2">
              <label className="block text-xs font-semibold text-gray-400 uppercase tracking-wider">
                Password
              </label>
            </div>
            <div className="relative">
              <span className="absolute inset-y-0 left-0 flex items-center pl-3.5 text-gray-500">
                <Lock size={18} />
              </span>
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Enter password"
                className="w-full pl-10 pr-4 py-3 bg-trading-darkBg border border-trading-border rounded-xl text-white placeholder-gray-500 focus:outline-none focus:border-trading-green"
                required
              />
            </div>
          </div>

          <button
            type="submit"
            disabled={loading}
            className="w-full py-3.5 bg-trading-green hover:bg-opacity-95 text-white font-bold rounded-xl transition duration-200 shadow-lg shadow-trading-green/20 disabled:opacity-50 disabled:cursor-not-allowed"
          >
            {loading ? 'Processing...' : isRegistering ? 'Register Account' : 'Connect Account'}
          </button>
        </form>

        <div className="mt-8 text-center border-t border-trading-border pt-6">
          <p className="text-gray-400 text-sm">
            {isRegistering ? 'Already have an account?' : "Don't have an account?"}
            <button
              onClick={() => {
                setIsRegistering(!isRegistering);
                setError('');
              }}
              className="ml-2 text-trading-green font-semibold hover:underline"
            >
              {isRegistering ? 'Log In' : 'Sign Up'}
            </button>
          </p>
        </div>
      </div>
    </div>
  );
}
