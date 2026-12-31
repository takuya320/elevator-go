// 画面に出す言葉をまとめる。状態を記号や内部用語ではなく文で伝えるための変換。

import type { Elevator, OperationState } from './types'

// 既定の ID（ev-1, ev-2, …）は「1号機」と読ませる。POST /elevators や reset で
// 付けられた任意の ID はそのまま見せる（勝手に番号を振ると API 上の ID と対応が取れなくなる）。
export function carName(id: string): string {
  const m = /^ev-(\d+)$/.exec(id)
  return m ? `${m[1]}号機` : id
}

// 次に扉を開ける階。サーバーの停止規則（docs/behavior.md §2）と同じ:
// 進行方向の先にある「かご内の行先・同じ向きのホール呼び」のうち最も近い階。無ければ
// 逆向きのホール呼びのうち最も先の階（そこで折り返す）。その方向に何も無ければ反転。
export function nextStop(e: Elevator): number | null {
  const cur = e.currentFloor
  const calls = e.assignedHallCalls
  const toward = (dir: 'up' | 'down'): number | null => {
    const beyond = (f: number) => (dir === 'up' ? f > cur : f < cur)
    const nearest = (fs: number[]) =>
      fs.length === 0 ? null : dir === 'up' ? Math.min(...fs) : Math.max(...fs)
    const farthest = (fs: number[]) =>
      fs.length === 0 ? null : dir === 'up' ? Math.max(...fs) : Math.min(...fs)
    const same = [
      ...e.destinationFloors,
      ...calls.filter((c) => c.direction === dir).map((c) => c.floor),
    ].filter(beyond)
    const opposite = calls.filter((c) => c.direction !== dir).map((c) => c.floor).filter(beyond)
    return nearest(same) ?? farthest(opposite)
  }
  if (e.direction === 'up') return toward('up') ?? toward('down')
  if (e.direction === 'down') return toward('down') ?? toward('up')
  const all = plannedStops(e).filter((f) => f !== cur)
  if (all.length === 0) return null
  const best = all.reduce((a, f) => {
    const df = Math.abs(f - cur)
    const da = Math.abs(a - cur)
    return df < da || (df === da && f > a) ? f : a
  })
  return toward(best > cur ? 'up' : 'down')
}

// 扉を開ける予定の階。かご内の行先（destinationFloors）に、割り当てられたホール呼びの
// 階を足したもの。
export function plannedStops(e: Elevator): number[] {
  return [...new Set([...e.destinationFloors, ...e.assignedHallCalls.map((c) => c.floor)])]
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

export function directionArrow(d: Elevator['direction']): string {
  return d === 'up' ? '▲' : d === 'down' ? '▼' : ''
}

export function stateChangeSentence(name: string, to?: OperationState): string {
  if (to === 'running') return `${name}の運転を再開しました。`
  if (to === 'maintenance') return `${name}を点検中にしました。`
  return `${name}を止めました。`
}
