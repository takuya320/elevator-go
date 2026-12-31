// API 失敗を画面に出すための最小の通知経路。
// 失敗は App 直下でもコンポーネントの奥（CarControls）でも起きるので、props で
// コールバックを配り回す代わりにモジュール単位の購読にしている。

type Listener = (message: string) => void

const listeners = new Set<Listener>()

export function onApiError(listener: Listener): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

// action は利用者に見せる操作名（「ホール呼び」など）。
export function reportApiError(action: string, err: unknown): void {
  console.error(action, err)
  const detail = err instanceof Error ? err.message : String(err)
  for (const listener of listeners) listener(`${action}に失敗しました: ${detail}`)
}
