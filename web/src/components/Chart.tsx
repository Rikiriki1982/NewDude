import { useEffect, useRef } from 'react'
import uPlot from 'uplot'
import 'uplot/dist/uPlot.min.css'
import { formatBps, type Series } from '../api'

function fmt(unit: string, v: number | null): string {
  if (v == null) return '–'
  if (unit === 'bps') return formatBps(v)
  if (unit === 's') return v >= 86400 ? `${(v / 86400).toFixed(1)} g` : `${Math.round(v / 3600)} h`
  return `${v.toFixed(v < 10 ? 1 : 0)}${unit === '%' ? '%' : unit ? ' ' + unit : ''}`
}

// Grafico a linea di una serie di metriche.
export default function Chart({ series, label, height = 220 }: { series: Series; label: string; height?: number }) {
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const el = ref.current
    if (!el) return
    const xs = series.points.map(p => p.t)
    const ys = series.points.map(p => p.v)
    const css = getComputedStyle(document.documentElement)
    const axis = { stroke: css.getPropertyValue('--muted'), grid: { stroke: css.getPropertyValue('--line') }, ticks: { stroke: css.getPropertyValue('--line') } }
    const plot = new uPlot({
      width: el.clientWidth, height,
      series: [
        { label: 'Ora', value: (_u, v) => v == null ? '–' : new Date(v * 1000).toLocaleString('it-IT') },
        { label, stroke: css.getPropertyValue('--accent'), width: 1.5, fill: 'rgba(80,160,255,0.08)', value: (_u, v) => fmt(series.unit, v) },
      ],
      axes: [{ ...axis, values: (_u, vals) => vals.map(v => new Date(v * 1000).toLocaleString('it-IT', series.step >= 3600 ? { day: '2-digit', month: '2-digit' } : { hour: '2-digit', minute: '2-digit' })) }, { ...axis, size: 70, values: (_u, vals) => vals.map(v => fmt(series.unit, v)) }],
      scales: { y: { range: (_u, min, max) => [Math.min(0, min ?? 0), Math.max(max ?? 1, series.unit === '%' ? 100 : 1)] } },
      legend: { show: true },
    }, [xs, ys], el)
    const ro = new ResizeObserver(() => plot.setSize({ width: el.clientWidth, height }))
    ro.observe(el)
    return () => { ro.disconnect(); plot.destroy() }
  }, [series, label, height])

  if (series.points.length === 0) return <p className="muted">Nessun dato nel periodo scelto.</p>
  return <div ref={ref} className="chart" />
}
