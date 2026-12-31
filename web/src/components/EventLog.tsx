import type { SimulationEvent } from '../types'
import { carName, stateChangeSentence } from '../describe'

// id は App 側で振る表示用の連番。イベント自体は一意なキーを持たない。
export type LogEntry = { id: number; event: SimulationEvent }

export function EventLog({ entries }: { entries: LogEntry[] }) {
  return (
    <section className="story" aria-label="いま起きたこと">
      <h2>いま起きたこと</h2>
      {entries.length === 0 ? (
        <p className="story-empty">階のボタンを押すと、ここに経過が出ます。</p>
      ) : (
        <ol className="story-list">
          {entries.map(({ id, event: e }) => (
            <li key={id}>
              <time dateTime={e.timestamp}>{formatTime(e.timestamp)}</time>
              <span>{sentence(e)}</span>
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

function sentence(e: SimulationEvent): string {
  const name = e.elevatorId ? carName(e.elevatorId) : ''
  const dir = e.direction === 'up' ? '上' : '下'
  switch (e.type) {
    case 'hall_call.requested':
      return `${e.floor}階で${dir}のボタンが押されました。${name}が向かいます。`
    case 'hall_call.served':
      return `${name}が${e.floor}階のお客さんを乗せました。`
    case 'hall_call.canceled':
      return `${e.floor}階の${dir}の呼び出しが取り消されました。`
    case 'hall_call.reassigned':
      // elevatorId 省略 = 受け入れ可能な号機が無く waiting に戻った。
      return e.elevatorId
        ? `${e.floor}階の呼び出しは、代わりに${name}が向かいます。`
        : `${e.floor}階の呼び出しは、向かえる号機が空くのを待っています。`
    case 'car_call.requested':
      return `${name}の中で${e.floor}階のボタンが押されました。`
    case 'elevator.arrived':
      return `${name}が${e.floor}階に着きました。`
    case 'elevator.state_changed':
      return stateChangeSentence(name, e.to)
  }
}

function formatTime(iso: string) {
  return new Date(iso).toLocaleTimeString('ja-JP', { hour12: false })
}
