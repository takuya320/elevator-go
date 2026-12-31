package usecase

// Repository ポートだけが domain にあるのは、それが集約のライフサイクルの契約
// （Find/Save と ErrBankNotInitialized）そのものだから。Locker / Clock /
// IDGenerator はドメインの語彙ではなく実行環境の関心事なので usecase 側に置く。
//
// 全 UseCase で共有する一個の Locker により、Find→処理→Save を直列化する。
// ElevatorBank はスレッドセーフでないため、これがないとティックとリクエストが
// 同時に走った際に状態が壊れる。
type Locker interface {
	Lock()
	Unlock()
}
