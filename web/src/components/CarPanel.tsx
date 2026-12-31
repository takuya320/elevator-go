import type { Elevator } from '../types'
import { reportApiError } from '../notify'
import { closeDoor, openDoor, setAutoReturnEnabled, setHomeFloor, setOperationState } from '../api'
import { carName, carStatus, directionArrow } from '../describe'

// かご内の操作盤。号機が多くても場所を取らないよう、選んだ 1 台分だけを出す。
export function CarPanel({
  elevators,
  selected,
  onSelect,
  optimisticFloors,
  onCarPress,
}: {
  elevators: Elevator[]
  selected: Elevator
  onSelect: (elevatorId: string) => void
  optimisticFloors: Set<number>
  onCarPress: (elevatorId: string, floor: number) => void
}) {
  const range = selected.floorRange
  const floors: number[] = []
  for (let f = range.max; f >= range.min; f--) floors.push(f)

  const name = carName(selected.id)
  const lit = new Set(selected.destinationFloors)
  const running = selected.operationState === 'running'

  const setState = (state: Elevator['operationState']) =>
    setOperationState(selected.id, state).catch((err) => reportApiError('運転状態の変更', err))

  return (
    <section className="panel" aria-label={`${name}の操作盤`}>
      {elevators.length > 1 && (
        <div className="panel-tabs" role="tablist" aria-label="操作するエレベーター">
          {elevators.map((e) => (
            <button
              key={e.id}
              role="tab"
              aria-selected={e.id === selected.id}
              className="panel-tab"
              onClick={() => onSelect(e.id)}
            >
              {carName(e.id)}
            </button>
          ))}
        </div>
      )}

      <div className={`panel-display ${running ? '' : 'unavailable'}`}>
        <span className="panel-arrow">{directionArrow(selected.direction)}</span>
        <span className="panel-floor num">{selected.currentFloor}</span>
        <span className="panel-status" aria-live="polite">
          {carStatus(selected)}
        </span>
      </div>

      <p className="panel-hint">{running ? '行きたい階を押してください' : '運転を再開すると階を選べます'}</p>
      <div className="panel-keys">
        {floors.map((f) => (
          <button
            key={f}
            className={`panel-key num ${lit.has(f) || optimisticFloors.has(f) ? 'lit' : ''} ${
              selected.currentFloor === f ? 'here' : ''
            }`}
            disabled={!running}
            aria-label={`${f}階へ行く`}
            aria-pressed={lit.has(f)}
            onClick={() => onCarPress(selected.id, f)}
          >
            {f}
          </button>
        ))}
      </div>

      <div className="panel-doors">
        <button
          className={`panel-wide ${selected.doorHoldOpen ? 'active' : ''}`}
          aria-pressed={selected.doorHoldOpen}
          onClick={() => openDoor(selected.id).catch((err) => reportApiError('扉を開く操作', err))}
        >
          扉を開けておく
        </button>
        <button
          className="panel-wide"
          onClick={() => closeDoor(selected.id).catch((err) => reportApiError('扉を閉じる操作', err))}
        >
          扉を閉める
        </button>
      </div>

      {running ? (
        <button className="panel-stop" onClick={() => setState('stopped')}>
          このエレベーターを止める
        </button>
      ) : (
        <button className="panel-stop resume" onClick={() => setState('running')}>
          運転を再開する
        </button>
      )}

      <details className="panel-more">
        <summary>くわしい設定</summary>
        <label className="panel-check">
          <input
            type="checkbox"
            checked={selected.operationState === 'maintenance'}
            onChange={(ev) => setState(ev.target.checked ? 'maintenance' : 'running')}
          />
          点検中にする
        </label>
        <label className="panel-check">
          <input
            type="checkbox"
            checked={selected.autoReturnEnabled}
            onChange={(ev) =>
              setAutoReturnEnabled(selected.id, ev.target.checked).catch((err) =>
                reportApiError('自動で戻る設定の切替', err),
              )
            }
          />
          用事が済んだら決まった階に戻る
        </label>
        <label className="panel-select">
          戻る階
          <select
            value={selected.homeFloor}
            onChange={(ev) =>
              setHomeFloor(selected.id, Number(ev.target.value)).catch((err) =>
                reportApiError('戻る階の変更', err),
              )
            }
          >
            {floors.map((f) => (
              <option key={f} value={f}>
                {f}階
              </option>
            ))}
          </select>
        </label>
      </details>
    </section>
  )
}
