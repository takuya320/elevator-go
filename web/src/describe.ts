// 画面に出す言葉をまとめる。状態を記号や内部用語ではなく文で伝えるための変換。

import type { Elevator, OperationState } from './types'

// 既定の ID（ev-1, ev-2, …）は「1号機」と読ませる。POST /elevators や reset で
// 付けられた任意の ID はそのまま見せる（勝手に番号を振ると API 上の ID と対応が取れなくなる）。
export function carName(id: string): string {
  const m = /^ev-(\d+)$/.exec(id)
  return m ? `${m[1]}号機` : id
}

// 次に止まる階。サーバーの StopSchedule.NextFloor と同じ規則
// （進行方向で最も近い階 → 無ければ反転して最も近い階）。
export function nextStop(e: Elevator): number | null {
  const stops = [...e.destinationFloors].sort((a, b) => a - b)
  if (stops.length === 0) return null
  const cur = e.currentFloor
  if (e.direction === 'up') return stops.find((f) => f > cur) ?? stops[stops.length - 1]
  if (e.direction === 'down') return [...stops].reverse().find((f) => f < cur) ?? stops[0]
  return stops.reduce((best, f) => {
    const df = Math.abs(f - cur)
    const db = Math.abs(best - cur)
    return df < db || (df === db && f > best) ? f : best
  })
}

export function carStatus(e: Elevator): string {
  if (e.operationState === 'stopped') return 'いまは止めています'
  if (e.operationState === 'maintenance') return '点検中です'
  if (e.doorHoldOpen) return `${e.currentFloor}階で扉を開けたまま待っています`
  if (e.doorState === 'open') return `${e.currentFloor}階で扉が開いています`
  const next = nextStop(e)
  if (next === null) return `${e.currentFloor}階で待っています`
  if (e.direction === 'idle') return `まもなく${next}階へ向かいます`
  return `${e.direction === 'up' ? '上' : '下'}へ動いています。次は${next}階に止まります`
}

// 止めた号機もサーバー上は direction を保ったままなので、動いているように見せない。
export function directionArrow(e: Elevator): string {
  if (e.operationState !== 'running') return ''
  return e.direction === 'up' ? '▲' : e.direction === 'down' ? '▼' : ''
}

export function stateChangeSentence(name: string, to?: OperationState): string {
  if (to === 'running') return `${name}の運転を再開しました。`
  if (to === 'maintenance') return `${name}を点検中にしました。`
  return `${name}を止めました。`
}
