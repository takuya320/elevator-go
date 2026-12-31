package elevator

import "context"

// 並行制御は usecase 層 (Locker) の責務。Repository は Find/Save に留める。
//
// Find が返す集約は実装によっては live なインスタンス（in-memory 実装がそうで、
// Save は差し替えでしかない）。したがって Save は巻き戻しの効くトランザクション
// 境界ではない。この前提を支えるため、集約の公開メソッドは all-or-nothing で
// あること: error を返す経路では一切の状態を書き換えない。途中まで変更してから
// error を返すと、Save を呼ばなくても壊れた状態が確定し、同じインスタンスを見る
// テストでは検出できない。
//
// Find がコピーを返す実装（DB 等）に移行すれば、この制約は不要になる。
type ElevatorBankRepository interface {
	Find(ctx context.Context) (*ElevatorBank, error)
	Save(ctx context.Context, bank *ElevatorBank) error
}
