import { useCallback, useEffect, useRef, useState } from 'react';
import { useTradingStore } from '../store/useTradingStore';
import { loadMarket, refreshAccount } from '../lib/data';

const FEEDS = ['market.orderbook', 'market.trades', 'market.candles'];

export type ConnectionStatus = 'connected' | 'disconnected' | 'connecting';

export function useWebSocket(): { status: ConnectionStatus } {
  const token = useTradingStore((s) => s.token);
  const selectedSymbol = useTradingStore((s) => s.selectedSymbol);

  const [status, setStatus] = useState<ConnectionStatus>('connecting');
  const wsRef = useRef<WebSocket | null>(null);
  const followedRef = useRef<string | null>(null);

  const send = (ws: WebSocket, action: 'subscribe' | 'unsubscribe', topic: string) => {
    ws.send(JSON.stringify({ action, topic }));
  };

  // follow pindah langganan ke satu saham dan memuat data awalnya.
  const follow = useCallback((symbol: string) => {
    const ws = wsRef.current;
    const previous = followedRef.current;
    if (ws?.readyState === WebSocket.OPEN && previous !== symbol) {
      if (previous) FEEDS.forEach((feed) => send(ws, 'unsubscribe', `${feed}:${previous}`));
      FEEDS.forEach((feed) => send(ws, 'subscribe', `${feed}:${symbol}`));
      followedRef.current = symbol;
    }
    void loadMarket(symbol);
  }, []);

  useEffect(() => {
    if (!token) return;
    // disposed menandai koneksi yang ditutup sengaja: jangan menyambung lagi.
    let disposed = false;
    let dropped = false;
    let retry: number | undefined;

    const handleMessage = (event: MessageEvent) => {
      const message = JSON.parse(event.data);
      // Token ditolak: keluar, jangan menyambung ulang dengan token yang sama.
      if (message?.code === 'auth_failed') {
        disposed = true;
        if (useTradingStore.getState().token === token) useTradingStore.getState().logout();
        return;
      }
      if (!message?.topic) return;
      const state = useTradingStore.getState();
      const current = message.data?.symbol === state.selectedSymbol;

      switch (message.topic.split(':')[0]) {
        case 'market.ticker':
          state.updateTicker(message.data);
          break;
        case 'market.orderbook':
          if (current) state.setOrderBook(message.data);
          break;
        case 'market.trades':
          if (current) state.mergeTrades([message.data]);
          break;
        case 'market.candles':
          if (current) state.mergeCandles([message.data]);
          break;
        case 'user.orders':
          refreshAccount();
          break;
      }
    };

    const connect = () => {
      const scheme = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      const ws = new WebSocket(`${scheme}//${window.location.host}/ws`);
      wsRef.current = ws;

      ws.onopen = () => {
        setStatus('connected');
        followedRef.current = null;
        // Server bisa saja baru menyala ulang: data lama dibuang.
        if (dropped) useTradingStore.getState().resetMarket();
        // Harus pesan pertama. Token tidak ditaruh di alamat, yang tercatat di log.
        ws.send(JSON.stringify({ action: 'auth', token }));
        send(ws, 'subscribe', 'market.ticker');
        send(ws, 'subscribe', 'user.orders');
        follow(useTradingStore.getState().selectedSymbol);
        refreshAccount();
      };
      ws.onmessage = handleMessage;
      ws.onclose = () => {
        if (disposed) return;
        dropped = true;
        setStatus('disconnected');
        // Lewat REST pun token diperiksa, jadi 401 tetap ketahuan.
        refreshAccount();
        retry = window.setTimeout(connect, 2000);
      };
    };

    // Ditunda satu putaran: efek yang langsung dibatalkan (StrictMode) tidak
    // sempat membuka koneksi.
    retry = window.setTimeout(connect, 0);

    return () => {
      disposed = true;
      window.clearTimeout(retry);
      const ws = wsRef.current;
      wsRef.current = null;
      if (!ws) return;
      ws.onmessage = null;
      // Menutup koneksi yang belum terbuka memunculkan error di konsol.
      if (ws.readyState === WebSocket.CONNECTING) ws.onopen = () => ws.close();
      else ws.close();
    };
  }, [token, follow]);

  useEffect(() => {
    if (token) follow(selectedSymbol);
  }, [token, selectedSymbol, follow]);

  return { status };
}
