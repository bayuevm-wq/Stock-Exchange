import { useEffect, useRef, useState } from 'react';
import { useTradingStore } from '../store/useTradingStore';

export function useWebSocket() {
  const {
    token,
    selectedSymbol,
    updateTicker,
    setOrderBook,
    addTrade,
    updateCandle,
    setPositions,
    user
  } = useTradingStore();

  const [status, setStatus] = useState<'connected' | 'disconnected' | 'connecting'>('connecting');
  const wsRef = useRef<WebSocket | null>(null);
  const reconnectTimeoutRef = useRef<number | null>(null);

  // Function to establish connection
  const connect = () => {
    if (wsRef.current) {
      wsRef.current.close();
    }

    setStatus('connecting');
    const wsProto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const host = window.location.hostname === 'localhost' ? 'localhost:8080' : window.location.host;
    const tokenQuery = token ? `?token=${encodeURIComponent(token)}` : '';
    const wsUrl = `${wsProto}//${host}/ws${tokenQuery}`;

    console.log(`Connecting to WebSocket: ${wsUrl}`);
    const ws = new WebSocket(wsUrl);
    wsRef.current = ws;

    ws.onopen = () => {
      console.log('WebSocket Connected');
      setStatus('connected');
      
      // Subscribe to selected symbol public feeds
      subscribeToSymbolFeeds(ws, selectedSymbol);

      // Subscribe to private feeds if authenticated
      if (token) {
        subscribeTopic(ws, 'user.orders');
        subscribeTopic(ws, 'user.positions');
      }
    };

    ws.onmessage = (event) => {
      try {
        const message = JSON.parse(event.data);
        if (!message || !message.topic) return;

        const [topicName] = message.topic.split(':');

        switch (topicName) {
          case 'market.ticker':
            updateTicker(message.data);
            break;
          case 'market.orderbook':
            if (message.data.symbol === selectedSymbol) {
              setOrderBook(message.data);
            }
            break;
          case 'market.trades':
            if (message.data.symbol === selectedSymbol) {
              addTrade(message.data);
            }
            break;
          case 'market.candles':
            if (message.data.symbol === selectedSymbol) {
              updateCandle(message.data);
            }
            break;
          case 'user.positions':
            // Recieved position update
            if (message.data.user_id === user?.id) {
              // We could update positions in-memory
              // Triggering a reload of positions/balances
              console.log('Position update received:', message.data);
            }
            break;
          default:
            break;
        }
      } catch (err) {
        console.error('Failed to parse WebSocket message:', err);
      }
    };

    ws.onclose = () => {
      console.log('WebSocket Disconnected. Reconnecting...');
      setStatus('disconnected');
      // Reconnect in 2 seconds
      reconnectTimeoutRef.current = window.setTimeout(() => {
        connect();
      }, 2000);
    };

    ws.onerror = (err) => {
      console.error('WebSocket Error:', err);
      ws.close();
    };
  };

  const subscribeTopic = (ws: WebSocket, topic: string) => {
    if (ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ action: 'subscribe', topic }));
    }
  };

  const unsubscribeTopic = (ws: WebSocket, topic: string) => {
    if (ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ action: 'unsubscribe', topic }));
    }
  };

  const subscribeToSymbolFeeds = (ws: WebSocket, symbol: string) => {
    subscribeTopic(ws, `market.ticker:${symbol}`);
    subscribeTopic(ws, `market.orderbook:${symbol}`);
    subscribeTopic(ws, `market.trades:${symbol}`);
    subscribeTopic(ws, `market.candles:${symbol}`);
  };

  const unsubscribeFromSymbolFeeds = (ws: WebSocket, symbol: string) => {
    unsubscribeTopic(ws, `market.ticker:${symbol}`);
    unsubscribeTopic(ws, `market.orderbook:${symbol}`);
    unsubscribeTopic(ws, `market.trades:${symbol}`);
    unsubscribeTopic(ws, `market.candles:${symbol}`);
  };

  // Connect on mount
  useEffect(() => {
    connect();

    return () => {
      if (wsRef.current) {
        wsRef.current.close();
      }
      if (reconnectTimeoutRef.current) {
        clearTimeout(reconnectTimeoutRef.current);
      }
    };
  }, [token]);

  // Resubscribe when selected symbol changes
  useEffect(() => {
    if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
      // We don't have a clean "prevSymbol" unless we store it.
      // But we can unsubscribe from all other tickers or just subscribe to the new one.
      // Better is to send a full subscribe of new symbol. To prevent duplicate streams,
      // we can subscribe. The backend checks for duplicate subscriptions in Hub.
      // Wait, let's explicitly subscribe to the new symbol feeds.
      subscribeToSymbolFeeds(wsRef.current, selectedSymbol);
    }
  }, [selectedSymbol]);

  return { status };
}
