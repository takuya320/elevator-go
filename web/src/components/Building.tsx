import type { CSSProperties } from 'react'
import type { Elevator, FloorRange, HallCall, SimulationState } from '../types'
import { hallKey } from '../App'
import { carName, directionArrow, plannedStops } from '../describe'

// 階数が多い建物でも縦に伸びすぎないよう、行の高さを階数で切り替える。
function rowHeight(floorCount: number): number {
  if (floorCount <= 14) return 58
  if (floorCount <= 30) return 44
  return 34
}

export function Building({
  state,
  selectedId,
  onSelect,
  optimisticHall,
  onHallPress,
}: {
  state: SimulationState
  selectedId: string
  onSelect: (elevatorId: string) => void
  optimisticHall: Set<string>
  onHallPress: (floor: number, direction: 'up' | 'down') => void
}) {
  // 全号機の floorRange は同一前提（同じ建物）。先頭から取り出す。
  const range = state.elevators[0].floorRange
  const floors: number[] = []
  for (let f = range.max; f >= range.min; f--) floors.push(f)

  const vars = { '--row': `${rowHeight(floors.length)}px`, '--floors': floors.length } as CSSProperties

  return (
    <section className="building" style={vars} aria-label="建物の断面">
      <div className="building-scroll">
        <div className="hall-col">
          <div className="col-head" />
          {floors.map((f) => (
            <HallRow
              key={f}
              floor={f}
              range={range}
              hallCalls={state.hallCalls}
              optimisticHall={optimisticHall}
              onHallPress={onHallPress}
            />
          ))}
        </div>
        {state.elevators.map((e) => (
          <ShaftColumn
            key={e.id}
            elevator={e}
            range={range}
            selected={e.id === selectedId}
            onSelect={onSelect}
          />
        ))}
      </div>
    </section>
  )
}

function HallRow({
  floor,
  range,
  hallCalls,
  optimisticHall,
  onHallPress,
}: {
  floor: number
  range: FloorRange
  hallCalls: HallCall[]
  optimisticHall: Set<string>
  onHallPress: (floor: number, direction: 'up' | 'down') => void
}) {
  // 点灯は hallCalls（active な呼び）で判定する。割当先が停止すると呼びは
  // waiting に戻り号機から外れるので、assignedHallCalls では消えてしまう。
  const here = hallCalls.filter((c) => c.floor === floor)
  const lit = (direction: 'up' | 'down') =>
    optimisticHall.has(hallKey(floor, direction)) || here.some((c) => c.direction === direction)

  return (
    <div className="hall-row">
      <div className="floor-num num">
        {floor}
        <small>階</small>
      </div>
      <div className="hall-buttons">
        {/* 最上階の上・最下階の下は押せない。位置がずれないよう枠だけ残す。 */}
        {floor === range.max ? (
          <span className="hall-button-gap" />
        ) : (
          <button
            className={`hall-button ${lit('up') ? 'lit' : ''}`}
            aria-label={`${floor}階で上に行くボタン`}
            aria-pressed={lit('up')}
            onClick={() => onHallPress(floor, 'up')}
          >
            ▲
          </button>
        )}
        {floor === range.min ? (
          <span className="hall-button-gap" />
        ) : (
          <button
            className={`hall-button ${lit('down') ? 'lit' : ''}`}
            aria-label={`${floor}階で下に行くボタン`}
            aria-pressed={lit('down')}
            onClick={() => onHallPress(floor, 'down')}
          >
            ▼
          </button>
        )}
      </div>
      <span className="hall-coming">{comingText(here)}</span>
    </div>
  )
}

function comingText(calls: HallCall[]): string {
  if (calls.length === 0) return ''
  const names = [...new Set(calls.flatMap((c) => (c.assignedElevatorId ? [carName(c.assignedElevatorId)] : [])))]
  // 割当先が無い = どの号機も応じられず waiting。ボタンは点いたままなので理由を添える。
  if (names.length === 0) return '向かえる号機を待っています'
  return `${names.join('と')}が来ます`
}

function ShaftColumn({
  elevator,
  range,
  selected,
  onSelect,
}: {
  elevator: Elevator
  range: FloorRange
  selected: boolean
  onSelect: (elevatorId: string) => void
}) {
  const name = carName(elevator.id)
  const open = elevator.doorState === 'open'
  const unavailable = elevator.operationState !== 'running'
  // 最上階を 0 行目とした行番号。CSS 側で --row を掛けて位置にする。
  const rowOf = (floor: number) => range.max - floor

  return (
    <div className="shaft-col">
      <button
        className={`plate ${selected ? 'selected' : ''} ${unavailable ? 'unavailable' : ''}`}
        aria-pressed={selected}
        aria-label={`${name}を選ぶ。いま${elevator.currentFloor}階`}
        onClick={() => onSelect(elevator.id)}
      >
        <span className="plate-name">{name}</span>
        <span className="plate-at num">
          <span className="plate-arrow">{directionArrow(elevator.direction)}</span>
          {elevator.currentFloor}
        </span>
      </button>
      <div className="shaft">
        {plannedStops(elevator).map((f) => (
          <span key={f} className={`stop-dot ${unavailable ? 'unavailable' : ''}`} style={{ '--at': rowOf(f) } as CSSProperties} />
        ))}
        <button
          className={`cab ${open ? 'open' : ''} ${selected ? 'selected' : ''} ${unavailable ? 'unavailable' : ''}`}
          style={{ '--at': rowOf(elevator.currentFloor) } as CSSProperties}
          aria-label={`${name}を選ぶ。${open ? '扉が開いています' : '扉は閉まっています'}`}
          onClick={() => onSelect(elevator.id)}
        >
          <span className="cab-door left" />
          <span className="cab-door right" />
          <span className="cab-tag">{name}</span>
        </button>
      </div>
    </div>
  )
}
