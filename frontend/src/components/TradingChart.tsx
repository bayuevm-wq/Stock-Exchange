import { useEffect, useRef, useState } from 'react';
import { createChart, ColorType, ISeriesApi } from 'lightweight-charts';
import { useTradingStore } from '../store/useTradingStore';
import { Maximize2, RefreshCw, BarChart2, Activity } from 'lucide-react';

export function TradingChart() {
  const { selectedSymbol, candles, setCandles } = useTradingStore();
  const chartContainerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<any>(null);
  const candleSeriesRef = useRef<ISeriesApi<'Candlestick'> | null>(null);
  const volumeSeriesRef = useRef<ISeriesApi<'Histogram'> | null>(null);
  const maSeriesRef = useRef<ISeriesApi<'Line'> | null>(null);

  const [timeframe, setTimeframe] = useState('1m');
  const [showMA, setShowMA] = useState(true);
  const [loading, setLoading] = useState(false);

  const host = window.location.hostname === 'localhost' ? 'localhost:8080' : window.location.host;
  const apiBase = `http://${host}/api`;

  // Fetch historical candles when symbol or timeframe changes
  useEffect(() => {
    const fetchCandles = async () => {
      setLoading(true);
      try {
        const response = await fetch(`${apiBase}/market/candles/${selectedSymbol}`);
        const data = await response.json();
        if (Array.isArray(data)) {
          // If no data returned, mock some initial candles so the chart has data
          if (data.length === 0) {
            const mockCandles = generateMockCandles(selectedSymbol);
            setCandles(mockCandles);
          } else {
            // Sort by timestamp
            data.sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime());
            setCandles(data);
          }
        }
      } catch (err) {
        console.error('Failed to fetch candles:', err);
        // Fallback mock
        setCandles(generateMockCandles(selectedSymbol));
      } finally {
        setLoading(false);
      }
    };

    fetchCandles();
  }, [selectedSymbol, timeframe]);

  // Create lightweight chart
  useEffect(() => {
    if (!chartContainerRef.current) return;

    // Create chart
    const chart = createChart(chartContainerRef.current, {
      layout: {
        background: { type: ColorType.Solid, color: '#1e222d' },
        textColor: '#d1d4dc',
      },
      grid: {
        vertLines: { color: '#2a2e39' },
        horzLines: { color: '#2a2e39' },
      },
      rightPriceScale: {
        borderColor: '#2a2e39',
      },
      timeScale: {
        borderColor: '#2a2e39',
        timeVisible: true,
      },
      width: chartContainerRef.current.clientWidth,
      height: 400,
    });

    chartRef.current = chart;

    // Add Candlestick series
    const candlestickSeries = (chart as any).addCandlestickSeries({
      upColor: '#00c076',
      downColor: '#ff3b30',
      borderVisible: false,
      wickUpColor: '#00c076',
      wickDownColor: '#ff3b30',
    });
    candleSeriesRef.current = candlestickSeries;

    // Add Volume histogram series
    const volumeSeries = (chart as any).addHistogramSeries({
      color: '#26a69a',
      priceFormat: {
        type: 'volume',
      },
      priceScaleId: '', // Overlay over chart
    });
    volumeSeries.current = volumeSeries; // wait, the ref name is volumeSeriesRef. Let's fix that.
    volumeSeriesRef.current = volumeSeries;

    // Overlay volume price scale
    volumeSeries.priceScale().applyOptions({
      scaleMargins: {
        top: 0.8, // volume at the bottom 20% of chart
        bottom: 0,
      },
    });

    // Add Moving Average line series
    const maSeries = (chart as any).addLineSeries({
      color: '#f2994a',
      lineWidth: 1.5,
      priceLineVisible: false,
    });
    maSeriesRef.current = maSeries;

    // Resize handler
    const handleResize = () => {
      if (chartContainerRef.current) {
        chart.resize(chartContainerRef.current.clientWidth, 400);
      }
    };

    window.addEventListener('resize', handleResize);

    return () => {
      window.removeEventListener('resize', handleResize);
      chart.remove();
    };
  }, []);

  // Update chart data whenever store candles change
  useEffect(() => {
    if (!candleSeriesRef.current || !volumeSeriesRef.current || !maSeriesRef.current || candles.length === 0) return;

    // Map store candles to lightweight-charts formats
    const chartData = candles.map(c => ({
      time: Math.floor(new Date(c.timestamp).getTime() / 1000) as any,
      open: c.open,
      high: c.high,
      low: c.low,
      close: c.close,
    }));

    const volumeData = candles.map(c => ({
      time: Math.floor(new Date(c.timestamp).getTime() / 1000) as any,
      value: c.volume,
      color: c.close >= c.open ? 'rgba(0, 192, 118, 0.3)' : 'rgba(255, 59, 48, 0.3)',
    }));

    candleSeriesRef.current.setData(chartData);
    volumeSeriesRef.current.setData(volumeData);

    // Calculate SMA (Simple Moving Average 9 periods)
    if (showMA && chartData.length >= 9) {
      const maData = [];
      for (let i = 8; i < chartData.length; i++) {
        let sum = 0;
        for (let j = 0; j < 9; j++) {
          sum += chartData[i - j].close;
        }
        maData.push({
          time: chartData[i].time,
          value: sum / 9,
        });
      }
      maSeriesRef.current.setData(maData);
    } else {
      maSeriesRef.current.setData([]);
    }

    // Fit content
    chartRef.current?.timeScale().fitContent();
  }, [candles, showMA]);

  return (
    <div className="flex flex-col bg-trading-panelBg border border-trading-border rounded-xl p-4 text-white">
      {/* Top Header controls */}
      <div className="flex items-center justify-between mb-4">
        <div className="flex items-center space-x-4">
          <div className="flex items-center space-x-2 text-sm font-bold text-gray-300">
            <Activity size={16} className="text-trading-green" />
            <span>{selectedSymbol}/USD</span>
          </div>

          {/* Timeframes */}
          <div className="flex bg-trading-darkBg rounded-lg p-1 text-xs">
            {['1m', '5m', '15m', '1h'].map(t => (
              <button
                key={t}
                onClick={() => setTimeframe(t)}
                className={`px-3 py-1 rounded-md font-semibold transition-colors ${
                  timeframe === t ? 'bg-trading-panelBg text-white' : 'text-gray-500 hover:text-gray-300'
                }`}
              >
                {t}
              </button>
            ))}
          </div>

          {/* Indicators Toggle */}
          <button
            onClick={() => setShowMA(!showMA)}
            className={`flex items-center space-x-1.5 px-2.5 py-1 rounded-lg text-xs font-semibold border border-trading-border transition-colors ${
              showMA ? 'bg-orange-500/10 text-orange-400 border-orange-500/20' : 'text-gray-400 hover:bg-trading-darkBg'
            }`}
          >
            <BarChart2 size={12} />
            <span>MA (9)</span>
          </button>
        </div>

        <div className="flex items-center space-x-3 text-gray-400">
          {loading && <RefreshCw size={14} className="animate-spin text-trading-green" />}
          <button onClick={() => setTimeframe(timeframe)} className="hover:text-white transition-colors">
            <RefreshCw size={14} />
          </button>
          <button className="hover:text-white transition-colors">
            <Maximize2 size={14} />
          </button>
        </div>
      </div>

      {/* Chart container */}
      <div className="relative w-full h-[400px]">
        {loading && candles.length === 0 && (
          <div className="absolute inset-0 flex items-center justify-center bg-[#1e222d] bg-opacity-70 z-10">
            <div className="w-10 h-10 border-4 border-trading-green border-t-transparent rounded-full animate-spin"></div>
          </div>
        )}
        <div ref={chartContainerRef} className="w-full h-full"></div>
      </div>
    </div>
  );
}

// Helper: Generates a realistic set of initial candles to render when database is empty
function generateMockCandles(symbol: string): any[] {
  const startPrices: Record<string, number> = {
    AAPL: 175.0,
    MSFT: 415.0,
    GOOG: 170.0,
    AMZN: 180.0,
    TSLA: 175.0,
  };

  const basePrice = startPrices[symbol] || 100.0;
  const list = [];
  let currentPrice = basePrice;
  const now = new Date();

  // Create 60 candles (1-minute intervals)
  for (let i = 60; i > 0; i--) {
    const time = new Date(now.getTime() - i * 60000);
    const change = (Math.random() - 0.5) * 1.5;
    const open = currentPrice;
    const close = currentPrice + change;
    const high = Math.max(open, close) + Math.random() * 0.5;
    const low = Math.min(open, close) - Math.random() * 0.5;
    const volume = 1000 + Math.random() * 9000;

    list.push({
      symbol,
      timestamp: time.toISOString(),
      open,
      high,
      low,
      close,
      volume,
    });

    currentPrice = close;
  }

  return list;
}
