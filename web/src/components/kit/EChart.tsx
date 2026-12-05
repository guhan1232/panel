import { useEffect, useRef } from 'react'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { themeStore } from '../../app/stores/theme'
import { useStore } from '../../app/stores/react'
import { chartPalette } from '../../utils'

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])

export interface EChartProps {
  option: echarts.EChartsCoreOption
  height?: number
  className?: string
  label: string
}

export function EChart({ option, height = 272, className, label }: EChartProps) {
  const element = useRef<HTMLDivElement>(null)
  const chart = useRef<echarts.ECharts | null>(null)
  const latest = useRef(option)
  const dark = useStore(themeStore).dark

  useEffect(() => {
    if (!element.current) return
    // React 19 StrictMode 以 Activity 语义重放 effect：同一 dom 可能残留未 dispose 的实例，init 会直接抛错。
    echarts.getInstanceByDom(element.current)?.dispose()
    const instance = echarts.init(element.current)
    chart.current = instance
    instance.setOption(latest.current, true)
    const observer = new ResizeObserver(() => instance.resize())
    observer.observe(element.current)
    const theme = themeStore.subscribe(() => instance.setOption(latest.current, true))
    return () => {
      theme()
      observer.disconnect()
      instance.dispose()
      chart.current = null
    }
  }, [])

  useEffect(() => {
    latest.current = option
    chart.current?.setOption(option, true)
  }, [option, dark])

  return <div ref={element} role="img" aria-label={label} className={`w-full ${className ?? ''}`} style={{ height }} />
}

export function lineChartOption(history: [number, Record<string, any>][], valueKeys: [string, string], valueFields: [string, string]): echarts.EChartsCoreOption {
  const p = chartPalette()
  const gradient = (color: string, alpha: number) => new echarts.graphic.LinearGradient(0, 0, 0, 1, [
    { offset: 0, color: hexToRgba(color, alpha) },
    { offset: 1, color: hexToRgba(color, 0.01) }
  ])
  const base = {
    animationDuration: 300,
    tooltip: { trigger: 'axis' as const, backgroundColor: p.surface, borderColor: p.line, borderWidth: 1, textStyle: { color: p.ink, fontSize: 12 } },
    legend: { top: 0, right: 0, itemWidth: 12, itemHeight: 8, textStyle: { color: p.muted, fontSize: 11 } },
    xAxis: { type: 'time' as const, axisLine: { show: false }, axisTick: { show: false }, axisLabel: { color: p.muted, fontSize: 10 } },
    yAxis: { type: 'value' as const, axisLabel: { color: p.muted, fontSize: 10 }, splitLine: { lineStyle: { color: p.line, type: 'dashed' } } },
    grid: { left: 44, right: 12, top: 30, bottom: 24 }
  }
  return {
    ...base,
    color: [p.accent, p.success],
    series: valueKeys.map((name, index) => ({
      name,
      type: 'line',
      showSymbol: false,
      smooth: true,
      lineStyle: { width: 2.2 },
      areaStyle: { color: gradient(index === 0 ? p.accent : p.success, 0.24) },
      data: history.map(([time, row]) => [time, Number(row[valueFields[index]]) || 0])
    }))
  }
}

export function networkChartOption(history: [number, Record<string, any>][]): echarts.EChartsCoreOption {
  const option = lineChartOption(history, ['下载', '上传'], ['recv', 'sent'])
  const p = chartPalette()
  return {
    ...option,
    color: [p.accent, p.warning],
    grid: { left: 64, right: 12, top: 30, bottom: 24 },
    yAxis: { type: 'value', axisLabel: { color: p.muted, fontSize: 10 }, splitLine: { lineStyle: { color: p.line, type: 'dashed' } } },
    tooltip: { trigger: 'axis', backgroundColor: p.surface, borderColor: p.line, borderWidth: 1, textStyle: { color: p.ink, fontSize: 12 } },
    series: [
      { name: '下载', type: 'line', showSymbol: false, smooth: true, data: history.map(([time, row]) => [time, row.recv]) },
      { name: '上传', type: 'line', showSymbol: false, smooth: true, data: history.map(([time, row]) => [time, row.sent]) }
    ]
  }
}

function hexToRgba(hex: string, alpha: number): string {
  const value = hex.replace('#', '')
  const full = value.length === 3 ? value.split('').map((char) => char + char).join('') : value
  const number = Number.parseInt(full, 16)
  return `rgba(${(number >> 16) & 255}, ${(number >> 8) & 255}, ${number & 255}, ${alpha})`
}
