import { useEffect, useRef, useState } from 'react';
import { CandlestickSeries, ColorType, HistogramSeries, LineSeries, createChart } from 'lightweight-charts';
import type { IChartApi, ISeriesApi, UTCTimestamp } from 'lightweight-charts';
import { useTradingStore } from '../store/useTradingStore';
import { BarChart2, Activity } from 'lucide-react';
import { NO_DATA } from '../lib/format';
import { chartDateTime, chartTick } from '../lib/time';

export function TradingChart() {
  const { selectedSymbol, candles } = useTradingStore();
  const chartContainerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<IChartApi | null>(null);
  const candleSeriesRef = useRef<ISeriesApi<'Candlestick'> | null>(null);
  const volumeSeriesRef = useRef<ISeriesApi<'Histogram'> | null>(null);
  const maSeriesRef = useRef<ISeriesApi<'Line'> | null>(null);

  const [showMA, setShowMA] = useState(true);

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
        tickMarkFormatter: (time: UTCTimestamp) => chartTick(time),
      },
      localization: {
        timeFormatter: (time: UTCTimestamp) => chartDateTime(time),
      },
      autoSize: true,
    });

    chartRef.current = chart;

    // Add Candlestick series
    candleSeriesRef.current = chart.addSeries(CandlestickSeries, {
      upColor: '#00c076',
      downColor: '#ff3b30',
      borderVisible: false,
      wickUpColor: '#00c076',
      wickDownColor: '#ff3b30',
    });

    // Add Volume histogram series
    const volumeSeries = chart.addSeries(HistogramSeries, {
      color: '#26a69a',
      priceFormat: {
        type: 'volume',
      },
      priceScaleId: '', // Overlay over chart
    });
    volumeSeriesRef.current = volumeSeries;

    // Overlay volume price scale
    volumeSeries.priceScale().applyOptions({
      scaleMargins: {
        top: 0.8, // volume at the bottom 20% of chart
        bottom: 0,
      },
    });

    // Add Moving Average line series
    maSeriesRef.current = chart.addSeries(LineSeries, {
      color: '#f2994a',
      lineWidth: 2,
      priceLineVisible: false,
    });

    return () => {
      chart.remove();
    };
  }, []);

  // Update chart data whenever store candles change
  useEffect(() => {
    if (!candleSeriesRef.current || !volumeSeriesRef.current || !maSeriesRef.current) return;

    // Map store candles to lightweight-charts formats
    const chartData = candles.map(c => ({
      time: Math.floor(Date.parse(c.timestamp) / 1000) as UTCTimestamp,
      // Grafik butuh angka dolar; hanya untuk digambar.
      open: c.open_cents / 100,
      high: c.high_cents / 100,
      low: c.low_cents / 100,
      close: c.close_cents / 100,
    }));

    const volumeData = candles.map((c, i) => ({
      time: chartData[i].time,
      value: c.volume,
      color: c.close_cents >= c.open_cents ? 'rgba(0, 192, 118, 0.3)' : 'rgba(255, 59, 48, 0.3)',
    }));

    candleSeriesRef.current.setData(chartData);
    volumeSeriesRef.current.setData(volumeData);

    // Calculate SMA (Simple Moving Average 9 periods)
    const maData = [];
    if (showMA) {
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
    }
    maSeriesRef.current.setData(maData);

    // Fit content
    chartRef.current?.timeScale().fitContent();
  }, [candles, showMA]);

  return (
    <div className="flex flex-col shrink-0 bg-trading-panelBg border border-trading-border rounded-xl p-4 text-white">
      {/* Top Header controls */}
      <div className="flex items-center justify-between mb-4">
        <div className="flex items-center space-x-4">
          <div className="flex items-center space-x-2 text-sm font-bold text-gray-300">
            <Activity size={16} className="text-trading-green" />
            <span>{selectedSymbol}/USD</span>
          </div>
          <span className="text-xs text-gray-500 font-semibold">1m</span>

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
      </div>

      {/* Chart container */}
      <div className="relative w-full h-[400px]">
        {candles.length === 0 && (
          <div className="absolute inset-0 flex items-center justify-center bg-[#1e222d] z-10 text-sm text-gray-500">
            {NO_DATA}
          </div>
        )}
        <div ref={chartContainerRef} className="w-full h-full"></div>
      </div>
    </div>
  );
}
