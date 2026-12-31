import { useEffect, useRef, useState } from 'react'
import { useSimulationStream } from './sse'
import { Building } from './components/Building'
import { CarPanel } from './components/CarPanel'
import { EventLog, type LogEntry } from './components/EventLog'
import { pressCar, pressHall, resetSimulation } from './api'
import { onApiError, reportApiError } from './notify'

const MAX_EVENT_LOG = 100

// optimistic は次の SSE 更新で消えるのが基本だが、即時 served / 即時開扉のように
// サーバ状態に痕跡が残らないケースだと smart 比較では消せない。
// auto-tick 間隔 (既定 1s) を超える保険値を置く。
const OPTIMISTIC_TTL_MS = 2000

// エラー表示を自動で消すまでの時間。読める長さは残しつつ、古い失敗が居座らないようにする。
const ERROR_BANNER_TTL_MS = 6000

export function App() {
  const state = useSimulationStream()

  const [optimisticHall, setOptimisticHall] = useState<Set<string>>(new Set())
  const [optimisticCar, setOptimisticCar] = useState<Map<string, Set<number>>>(new Map())
  // SSE が運ぶ events は「直近の差分」だけ。ログとしての履歴はクライアントで保持する。
  // イベント自体に一意な ID が無いので React key 用の連番をここで振る
  // （timestamp は同一 tick 内で重複し、配列 index は prepend でずれるため）。
  const [eventLog, setEventLog] = useState<LogEntry[]>([])
  const eventSeq = useRef(0)
  // 失敗を console にしか出さないと、409（割当不能）などでボタンが黙って消灯するだけになる。
  const [apiError, setApiError] = useState<string | null>(null)
  // 操作盤に出す号機。reset で号機構成が変わると ID が消えることがあるので、
  // 見つからなければ先頭に戻す（描画時に解決し、古い ID を state に残さない）。
  const [selectedId, setSelectedId] = useState<string | null>(null)

  useEffect(() => onApiError(setApiError), [])

  useEffect(() => {
    if (apiError === null) return
    const timer = window.setTimeout(() => setApiError(null), ERROR_BANNER_TTL_MS)
    return () => window.clearTimeout(timer)
  }, [apiError])

  useEffect(() => {
    if (!state || !state.events || state.events.length === 0) return
    // ログは新しい順に並べる。同じ tick の中も発生順の逆にしないと
    // 「乗せました」の下に「着きました」が来て読む順が崩れる。
    const stamped = state.events.map((event) => ({ id: eventSeq.current++, event })).reverse()
    setEventLog((prev) => [...stamped, ...prev].slice(0, MAX_EVENT_LOG))
  }, [state])

  useEffect(() => {
    if (!state) return
    setOptimisticHall((prev) => {
      if (prev.size === 0) return prev
      const next = new Set<string>()
      for (const key of prev) {
        const [dir, floorStr] = key.split(':')
        const floor = Number(floorStr)
        const direction = dir as 'up' | 'down'
        const confirmed = state.hallCalls.some(
          (c) => c.floor === floor && c.direction === direction,
        )
        if (!confirmed) next.add(key)
      }
      return next
    })
    setOptimisticCar((prev) => {
      if (prev.size === 0) return prev
      const next = new Map<string, Set<number>>()
      for (const [eid, floors] of prev) {
        const ev = state.elevators.find((e) => e.id === eid)
        const dests = new Set(ev?.destinationFloors ?? [])
        const remaining = new Set<number>()
        for (const f of floors) {
          if (!dests.has(f)) remaining.add(f)
        }
        if (remaining.size > 0) next.set(eid, remaining)
      }
      return next
    })
  }, [state])

  const removeOptimisticHall = (key: string) =>
    setOptimisticHall((prev) => {
      if (!prev.has(key)) return prev
      const next = new Set(prev)
      next.delete(key)
      return next
    })

  const removeOptimisticCar = (elevatorId: string, floor: number) =>
    setOptimisticCar((prev) => {
      const set = prev.get(elevatorId)
      if (!set || !set.has(floor)) return prev
      const next = new Map(prev)
      const newSet = new Set(set)
      newSet.delete(floor)
      if (newSet.size === 0) next.delete(elevatorId)
      else next.set(elevatorId, newSet)
      return next
    })

  const onHallPress = (floor: number, direction: 'up' | 'down') => {
    const key = hallKey(floor, direction)
    setOptimisticHall((prev) => new Set(prev).add(key))
    const timer = window.setTimeout(() => removeOptimisticHall(key), OPTIMISTIC_TTL_MS)
    pressHall(floor, direction).catch((err) => {
      reportApiError('ホール呼び', err)
      window.clearTimeout(timer)
      removeOptimisticHall(key)
    })
  }

  const onCarPress = (elevatorId: string, floor: number) => {
    setOptimisticCar((prev) => {
      const next = new Map(prev)
      const set = new Set(next.get(elevatorId) ?? [])
      set.add(floor)
      next.set(elevatorId, set)
      return next
    })
    const timer = window.setTimeout(
      () => removeOptimisticCar(elevatorId, floor),
      OPTIMISTIC_TTL_MS,
    )
    pressCar(elevatorId, floor).catch((err) => {
      reportApiError('行先指定', err)
      window.clearTimeout(timer)
      removeOptimisticCar(elevatorId, floor)
    })
  }

  const onReset = () => {
    setOptimisticHall(new Set())
    setOptimisticCar(new Map())
    setEventLog([])
    resetSimulation().catch((err) => reportApiError('リセット', err))
  }

  const selected = state?.elevators.find((e) => e.id === selectedId) ?? state?.elevators[0]
  const waiting = state?.hallCalls.length ?? 0

  return (
    <div className="app">
      <header className="app-header">
        <div className="app-title">
          <h1>エレベーターのうごき</h1>
          <p className="app-now" aria-live="polite">
            {!state
              ? 'つないでいます…'
              : waiting > 0
                ? `${waiting}か所でお客さんが待っています`
                : 'いま待っているお客さんはいません'}
          </p>
        </div>
        <div className="app-tools">
          <span className="app-tick">
            経過 <span className="num">{state?.tick ?? '—'}</span>
          </span>
          <a className="tool" href="/docs" target="_blank" rel="noreferrer">
            API の説明を見る
          </a>
          <button className="tool" onClick={onReset}>
            はじめからやり直す
          </button>
        </div>
      </header>
      {apiError !== null && (
        <div className="error-banner" role="alert">
          <span className="error-banner-text">{apiError}</span>
          <button
            className="error-banner-close"
            aria-label="エラー表示を閉じる"
            onClick={() => setApiError(null)}
          >
            ×
          </button>
        </div>
      )}
      {state && selected ? (
        <>
          <div className="stage">
            <Building
              state={state}
              selectedId={selected.id}
              onSelect={setSelectedId}
              optimisticHall={optimisticHall}
              onHallPress={onHallPress}
            />
            <CarPanel
              elevators={state.elevators}
              selected={selected}
              onSelect={setSelectedId}
              optimisticFloors={optimisticCar.get(selected.id) ?? new Set()}
              onCarPress={onCarPress}
            />
          </div>
          <EventLog entries={eventLog} />
        </>
      ) : state ? (
        <p className="loading">エレベーターがありません。「はじめからやり直す」で既定の構成に戻せます。</p>
      ) : (
        <p className="loading">つないでいます…</p>
      )}
    </div>
  )
}

// 区切りは ':' 固定。floor 先頭・'-' 区切りだと負数階（地下階）で split が壊れる。
export const hallKey = (floor: number, direction: 'up' | 'down') => `${direction}:${floor}`
