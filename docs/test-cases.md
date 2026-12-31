# ドメインテストケース

`docs/behavior.md` の振る舞い仕様を担保するテスト一覧。実装より先に書く（TDD）。

> Handler / UseCase の入出力テストは別途。本書はドメイン層 (`internal/domain/elevator`) のみ対象。

## 1. Value Object

### `Floor`
- `Above()` / `Below()` で隣接階を返す
- `Equals` の同値判定
- 負値 (`-1`) でも生成できる（範囲チェックは `BuildingSpec` 側）

### `BuildingSpec`
- `min >= max` で `NewBuildingSpec` がエラー
- 階数が `MaxFloors`（200）ちょうどは可、超えるとエラー
- `Contains` が範囲内/外を正しく判定
- `CanCall(maxFloor, up)` → `false`
- `CanCall(minFloor, down)` → `false`
- `CanCall(floor, idle)` → `false`
- `CanCall(範囲外, *)` → `false`

### `floorSet`
- 同じ階を 2 回 `add` しても 1 件
- `sorted()` は昇順（地下階を含む）
- `remove` で除去できる、未登録階の `remove` は no-op

### `Direction` / `DoorState` / `OperationState` / `HallCallStatus`
- 文字列値が API 仕様 (`docs/api.md` §2) と一致

---

## 2. `Elevator` Entity

### 初期状態
- `NewElevator(id, initial)` → `currentFloor=initial`, `direction=idle`, `doorState=closed`, `operationState=running`, `carCalls` 空

### `pressCarButton`
- 通常追加で `carCalls` に入る
- 現在階と同じ階を指定 → `doorState=open`、`carCalls` には**入らない**
- `operationState=stopped` で呼ぶ → `ErrElevatorNotRunning`
- `operationState=maintenance` で呼ぶ → `ErrElevatorNotRunning`

### `advanceOneTick` (§1.1, §4.1)
- `running, idle, closed, empty` で tick → 何も変わらない
- `running, idle, closed, carCalls={5}` (current=3) で tick → `currentFloor=4`, `direction=up`, `closed`
- 移動して目的階到達 → `currentFloor=5`, `door=open`, `carCalls` から `5` が消える。先に用事が無ければ `direction=idle`
- `door=open, dwell>0` で tick → `door=open` のまま、dwell を 1 消費して終了
- `door=open, dwell=0` で tick → `door=closed`、移動しない（同 tick で動かない）
- 自動帰還オンで `idle, closed, empty, current!=home` で tick → home へ 1 階回送（停止要求には積まない）
- 停止要求が無くなって扉が閉まる tick → `direction=idle`
- `operationState=stopped` で tick → 状態変化なし

### 停止順序 (§2)
- `current=3, 上昇中, carCalls={2,5,7}` → 到達順は `5, 7, 2`
- `current=8, 下降中, carCalls={3,6,10}` → 到達順は `6, 3, 10`
- `current=5, idle, carCalls={2,7}` → 最初に向かうのは距離が近い `7`

### 方向つきの停止 (§2.2, §2.3)
- 上昇中の号機は、途中の階の「下」呼びでは止まらない。先の用事を済ませ、折り返してから消化する
- 逆方向の呼びが複数あるときは最も先の階で折り返し、手前は戻りで拾う
- 着いた階で折り返すなら、着いた時点で出発方向が反転する。同じ階の呼びはその方向のものだけ即時に受ける
- ホール呼びに応じて約束した出発方向は、行先が押されないまま閉扉すると決め直される
- 「閉」ボタンでも約束は決め直される
- 扉を開けたまま止めて再開しても、約束と逆方向の呼びは受けない
- 走行中に止めると `direction=idle` になる。かご内の行先は残り、再開すると向かう

### 自動帰還 (§2.4)
- 回送中にホーム階を変える → 新しいホーム階へ向かう
- 回送中に自動帰還を切る → その場で止まる
- 回送中の号機は配車上 idle と同じ扱い（逆方向の呼びでも近ければ引き受ける）

### 生存性
- 乱数（seed 固定）で呼びと行先を押し続けたあと、押すのをやめれば全て消化され、全号機が扉を閉じて idle に戻る
- 呼びを消化した号機は、必ずその呼びの方向へ出発を約束している

---

## 3. `HallCall` Entity

- `direction=idle` で `NewHallCall` → `ErrInvalidHallCallDirection`
- 初期状態は `status=waiting`, `assignedElevatorID=nil`
- `assignTo(id)` → `status=assigned`, `assignedElevatorID=id`
- `markServed()` → `status=served`
- `cancel()` で `waiting`/`assigned` → `canceled`
- `cancel()` を `served` に対して呼んでも変化しない

---

## 4. `DispatchPolicy` / `NearestAvailableElevatorPolicy` (§3)

- `running` 1 台のみ → 必ずそれを選ぶ
- 距離が異なる 2 台 → 近い方を選ぶ
- 距離同点で `idle` と `up` が混在 → `idle` を選ぶ
- 距離同点 + `direction` 同じ → `ElevatorID` 昇順で先頭
- 全台 `stopped` → `ErrNoAvailableElevator`
- `running` のうち候補が 0 台（全 stopped/maintenance）→ `ErrNoAvailableElevator`

---

## 5. `ElevatorBank` Aggregate Root

### `PressHallButton`
- 通常呼び → 新規 `HallCall` 作成、`assigned` 状態。号機の `carCalls` には入らない（ホール呼びの階でかご内ボタンを点けない）
- 同じ `(floor, direction)` で `waiting`/`assigned` がある → 既存をそのまま返し、新規作成しない
- 最上階で `up` → `ErrInvalidHallCallDirection`
- 最下階で `down` → `ErrInvalidHallCallDirection`
- `direction == idle` → `ErrInvalidHallCallDirection`
- 範囲外階 → `ErrInvalidFloor`
- 全号機 `stopped` / `maintenance` → `ErrNoAvailableElevator`、`HallCall` は登録されない（副作用なし）

### `PressCarButton`
- 通常指定 → 該当号機の `carCalls` に追加
- 範囲外階 → `ErrInvalidDestinationFloor`
- 存在しない `elevatorID` → `ErrElevatorNotFound`
- `operationState != running` の号機 → `ErrElevatorNotRunning`
- 現在階と同じ階指定 → 開扉のみ（成功）

### `AdvanceOneTick`
- 全号機の `advanceOneTick` を呼ぶ
- 割当済み `HallCall` の階で号機が開扉し、出発方向が呼びと合う → `served` に遷移
- 取り消した呼びの階へは向かわない
- `served` 後に再度 tick しても多重遷移しない

### 参照系・追加系（HTTP ハンドラ）
- `GET /elevators` → `ElevatorID` 昇順
- `GET /elevators/{id}` → 未知の ID は 404 `ELEVATOR_NOT_FOUND`
- `POST /elevators` → 201。`homeFloor` は `initialFloor` を引き継ぐ。追加後は配車候補に入る
- `POST /elevators` の異常系 → ID 重複・空 ID は 400 `INVALID_REQUEST`、範囲外階は 400 `OUT_OF_RANGE`
- 完了済み（served / canceled）は直近 100 件だけ残り、古い順に消える。active は消えない
- `GET /hall-calls` → 無指定は served / canceled も含む（保持している）全件。`status` は複数指定可、未知の値は 400
- `GET /hall-calls?floor=` → 絞り込みなので範囲外でも 0 件（エラーにしない）
- `GET /floors/{floor}/hall-calls` → 階がリソースなので範囲外は 400 `OUT_OF_RANGE`

### 再割当 (`behavior.md` §3.4)
- 割当先が `stopped` になり他号機が居る → 次 tick でその号機に `assigned` し直し、その tick から動き出す。元の担当は再開してもその階へ行かない
- 引き受けられる号機がゼロ → `waiting` に戻るが呼びは残る（`HallCalls()` から消えない）
- `waiting` のまま tick を重ねても状態は変わらない
- 複数の呼びが待っているときは、受付の古い順に振り直す（ID の大小に左右されない）
- 号機が `running` に復帰 → 次 tick で再び `assigned`
- 割当先が「開」保持で他階に留まり、動ける他号機が居る → 次 tick でその号機に振り直す
- 「開」保持中の号機しか居ない → 新規呼びは拒否せず受理、`assigned` のまま保持し、閉で応答
- 「開」保持中の号機が居る階の呼び → 約束している出発方向と合えば、その号機が即時 `served`
- 「開」保持中の号機が居る階の、約束と逆方向の呼び → 動ける他号機へ振り直す
- イベント: 再割当時は `HallCallReassigned{ElevatorID: 新号機}`、割当解除時は `ElevatorID` 空。
  `waiting` 滞留中は毎 tick 発行しない

### `VisibleElevatorsFrom` (§ `domain.md` §10)
- 範囲外 floor → `ErrInvalidFloor`
- `operationState != running` → `unavailable`
- 同階で `door=open` → `arrived`
- `direction=up` で `currentFloor < viewer` → `approaching`
- `direction=down` で `currentFloor > viewer` → `approaching`
- 同階で移動中 / `closed` → `passing`
- それ以外 → `away`

---

## 6. シナリオテスト（結合）

ドメインのみで完結するシナリオを最低 1 本通す。

### シナリオ A: 単独号機の往復
```text
setup: building 1-10, elevator ev-1 at 1F
1. PressHallButton(5, up)        → ev-1 に割当
2. tick × 4                       → ev-1: 5F, door=open, HallCall served
3. PressCarButton(ev-1, 8)        → carCalls={8}
4. tick × 1                       → door=open のまま（dwell 消費）
5. tick × 1                       → door=closed
6. tick × 3                       → ev-1: 8F, door=open
```

### シナリオ B: 2 号機の振り分け
```text
setup: ev-1 at 1F, ev-2 at 10F
1. PressHallButton(8, down)       → ev-2 に割当（距離 2）
2. PressHallButton(2, up)         → ev-1 に割当（距離 1）
3. tick × N                       → 両方 served になる
```

---

## 7. テスト命名規則

```text
TestElevator_pressCarButton
TestElevator_AdvanceOneTick_OpensDoorOnArrival
TestElevatorBank_PressHallButton_RejectsTopFloorUp
```

`Test<対象>_<メソッド>_<期待される振る舞い>` で揃える。テーブルテストは `cases := []struct{...}` で定義する。
