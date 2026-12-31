# Elevator ドメイン設計

`docs/api.md` の API を、戦略的 DDD + クリーンアーキテクチャで実装するためのドメインモデル設計。

## 1. 戦略的 DDD

### コアドメイン

```text
エレベーター配車・運行制御 (Elevator Dispatching / Operation)
```

複数の呼び出しに対し、どのエレベーターを割り当て、どの順で動かし、どの状態を利用者に見せるか — が本質。CRUD ではない。

### 境界づけられたコンテキスト

MVP では 1 コンテキストに集約する:

```text
Elevator Operation Context
```

責務: 状態管理 / ホール呼び受付 / 行き先指定受付 / 配車 / tick 進行 / 可視状態の生成

将来分割候補（今は分けない）:

| Context                       | 責務                              |
|-------------------------------|---------------------------------|
| Building Management Context   | 建物・階・運行時間帯                  |
| Maintenance Context           | 点検・停止・異常・復旧                 |
| Monitoring Context            | ログ・メトリクス・稼働状況              |
| Simulation Context            | tick・リセット・シナリオ実行            |
| User Interface Context        | フロア表示盤・かご内表示              |

### ユビキタス言語

| 用語              | 意味                       |
|-----------------|--------------------------|
| Elevator        | エレベーターのかご               |
| Floor           | 階（地下は負値）                |
| Hall Call       | フロアの上下ボタン押下             |
| Car Call        | かご内の行き先ボタン押下            |
| Direction       | 上昇 / 下降 / 停止             |
| Door State      | ドア状態                     |
| Operation State | 運行状態                     |
| Dispatch        | 呼び出しにエレベーターを割り当てる行為   |
| Stops           | 号機が応じる停止要求（かご内の行先 + 割当済みホール呼び） |
| Tick            | シミュレーションの 1 ステップ        |
| Visible Status  | n 階にいる人から見える派生状態         |

---

## 2. アーキテクチャ

### 依存方向

```text
interface/http  →  usecase  →  domain
                       ↑
              infrastructure (実装で domain の interface を満たす)
```

`domain` は DB / HTTP / JSON / フレームワークに依存させない。

### パッケージ構成

```text
internal/
  domain/
    elevator/
      building_spec.go
      direction.go
      door_state.go
      operation_state.go
      floor.go
      elevator_id.go
      hall_call.go
      hall_call_id.go
      hall_call_status.go
      floor_set.go
      route.go
      elevator.go
      elevator_bank.go
      dispatch_policy.go
      nearest_elevator_policy.go
      visible_status.go
      repository.go
      errors.go
      events.go
      doc.go
  usecase/
    press_hall_button.go
    press_car_button.go
    advance_tick.go
    reset_simulation.go
    get_visible_elevators.go
    get_state.go             # SSE 初期状態用（tick を進めない読み取り）
    door_control.go          # OpenDoor / CloseDoor
    patch_elevator.go
    cancel_hall_call.go
    clock.go                 # Port: Clock / SimulationClock
    simulation_clock.go
    id_generator.go          # Port: IDGenerator
    locker.go                # Port: Locker
    dto.go
  interface/http/
    oapi/                    # OpenAPI 生成コード
    server/                  # handler / router / errors / convert / SSE / static
  infrastructure/
    persistence/memory/
      elevator_bank_repository.go
      simulation_clock.go
    clock/
    id/
    sync/                    # Locker の mutex 実装
```

Presenter / request / response は別パッケージに切らず、`server` 内の `convert.go`（DTO → 生成型）
と `errors.go`（ドメイン sentinel → HTTP）に寄せている。

---

## 3. モデル全体像

```text
ElevatorBank (Aggregate Root)
├── BuildingSpec (VO)
├── Elevator[] (Entity)
│   ├── ElevatorID (VO)
│   ├── Floor (VO)               -- currentFloor
│   ├── Direction (VO)
│   ├── DoorState (VO)
│   ├── OperationState (VO)
│   └── carCalls (階の集合)     -- かご内で押された行先
├── HallCall[] (Entity)
│   ├── HallCallID (VO)
│   ├── Floor (VO)
│   ├── Direction (VO)
│   ├── HallCallStatus (VO)
│   └── ElevatorID? (assigned)
└── DispatchPolicy (Domain Service)
```

`CarCall` は独立 Entity ではなく、`Elevator.carCalls`（階の集合）への追加として表現する（かご内ボタンの点灯は `carCalls` に含まれているか否かで決まる）。

ホール呼びによる停止は `Elevator` に写しを持たない。号機が応じる停止要求（`stops`）は「`carCalls` + この号機に `assigned` な `HallCall`」で、後者は集約が tick ごとに導出して渡す。割当を唯一の事実にすることで、取消・再割当と号機の行き先がずれない（規則は `docs/behavior.md` §2）。

### クラス図

```mermaid
classDiagram
    direction LR

    namespace AggregateRoot {
        class ElevatorBank {
            <<Aggregate Root>>
            -BuildingSpec spec
            -map~ElevatorID,Elevator~ elevators
            -map~HallCallID,HallCall~ hallCalls
            -DispatchPolicy policy
            -DomainEvent[] events
            +PressHallButton(...)
            +PressCarButton(...)
            +AdvanceOneTick()
            +DrainEvents() DomainEvent[]
        }
    }

    namespace Entities {
        class Elevator {
            <<Entity>>
            -ElevatorID id
            -Floor currentFloor
            -Direction direction
            -DoorState doorState
            -OperationState operationState
            -floorSet carCalls
            -bool returning
            -int doorDwell
            -Floor homeFloor
            -bool autoReturnEnabled
            +pressCarButton(Floor)
            +advanceOneTick(hallStops)
            +openDoor() / closeDoor()
        }
        class HallCall {
            <<Entity>>
            -HallCallID id
            -Floor floor
            -Direction direction
            -HallCallStatus status
            -ElevatorID? assignedElevatorID
            +assignTo(ElevatorID)
            +markServed() / cancel()
        }
    }

    namespace ValueObjects {
        class Floor {
            <<Value Object>>
            -int value
            +Above() / Below() / Distance()
        }
        class BuildingSpec {
            <<Value Object>>
            -Floor min
            -Floor max
            +Contains() / CanCall()
        }
        class stops {
            <<Value Object>>
            -floorSet car
            -hallStop[] hall
            +heading() / dueAt()
        }
        class ElevatorID {
            <<Value Object>>
        }
        class HallCallID {
            <<Value Object>>
        }
        class Direction {
            <<enumeration>>
            up / down / idle
        }
        class DoorState {
            <<enumeration>>
            open / closed
        }
        class OperationState {
            <<enumeration>>
            running / stopped / maintenance
        }
        class HallCallStatus {
            <<enumeration>>
            waiting / assigned / served / canceled
        }
    }

    namespace DomainService {
        class DispatchPolicy {
            <<interface>>
            +SelectElevator(HallCall, Elevator[]) Elevator
        }
        class NearestAvailableElevatorPolicy {
            <<Domain Service>>
        }
    }

    namespace Port {
        class ElevatorBankRepository {
            <<Repository Port>>
            +Find(ctx) ElevatorBank
            +Save(ctx, ElevatorBank)
        }
    }

    namespace DomainEvents {
        class DomainEvent {
            <<interface>>
            +EventName() string
        }
        class HallCallRequested { <<Event>> }
        class HallCallServed { <<Event>> }
        class HallCallCanceled { <<Event>> }
        class CarCallRequested { <<Event>> }
        class ElevatorArrived { <<Event>> }
        class ElevatorStateChanged { <<Event>> }
    }

    ElevatorBank *-- "1" BuildingSpec
    ElevatorBank "1" *-- "*" Elevator : elevators
    ElevatorBank "1" *-- "*" HallCall  : hallCalls
    ElevatorBank o-- "1" DispatchPolicy
    ElevatorBank ..> DomainEvent : emits

    Elevator *-- ElevatorID
    Elevator *-- "currentFloor" Floor
    Elevator *-- Direction
    Elevator *-- DoorState
    Elevator *-- OperationState
    Elevator ..> stops : tick ごとに組み立てる

    HallCall *-- HallCallID
    HallCall *-- Floor
    HallCall *-- Direction
    HallCall *-- HallCallStatus
    HallCall ..> ElevatorID : assignedTo

    stops o-- "*" Floor

    DispatchPolicy <|.. NearestAvailableElevatorPolicy

    DomainEvent <|.. HallCallRequested
    DomainEvent <|.. HallCallServed
    DomainEvent <|.. HallCallCanceled
    DomainEvent <|.. CarCallRequested
    DomainEvent <|.. ElevatorArrived
    DomainEvent <|.. ElevatorStateChanged

    ElevatorBankRepository ..> ElevatorBank : loads/saves
```

> 集約境界・Entity/VO 区別・Event の派生関係は機械的には拾えないので手書きで意味づけしている。
> 構造（フィールド・シグネチャ）に変化があったら手で追従する。

---

## 4. Aggregate 設計判断

### Aggregate Root: `ElevatorBank` を採用

| 観点              | 判断                                                            |
|-----------------|---------------------------------------------------------------|
| API の主な単位    | `/floors/{floor}/elevators`、`/simulation/tick` など建物全体に近い   |
| 配車ロジック      | 複数台にまたがる判断なので、束ねる Root が必要                          |
| 整合性           | ホール呼びの重複防止・割当はバンク全体の不変条件                          |

`Elevator` を Root にすると配車が外部 Domain Service に逃げて、トランザクション境界が曖昧になる。MVP では `ElevatorBank` 一括で扱う。

### 不変条件（ElevatorBank が守る）

- 同じ `(floor, direction)` で `waiting`/`assigned` の `HallCall` は同時に 1 つまで
- ホール呼びは必ず `running` のエレベーターに割り当てる、または割当不可エラー
- `HallCall.assignedElevatorID` が指す `Elevator` は必ず `elevators` に存在する
- `Elevator.carCalls` は `BuildingSpec.Contains` を満たす階のみを含む
- 号機が向かうホール呼びの階は、その号機に `assigned` な `HallCall` の階と常に一致する（号機側に写しを持たないので、ずれようがない）

---

## 5. Value Object

### Floor

階番号は `int` の裸ではなく VO で包む。**地下対応のため `value < 1` を弾かない**（既存の `FloorRange{Min:-2, Max:20}` 仕様に合わせる）。範囲チェックは `BuildingSpec` の責務にする。

```go
type Floor struct{ value int }

func NewFloor(v int) Floor              { return Floor{value: v} }
func (f Floor) Value() int              { return f.value }
func (f Floor) Above() Floor            { return Floor{f.value + 1} }
func (f Floor) Below() Floor            { return Floor{f.value - 1} }
func (f Floor) Equals(o Floor) bool     { return f.value == o.value }
```

> 注: 0 階を「無効」として扱うかは建物仕様次第（多くのビルで 0 階はない）。これは `BuildingSpec` のバリデーションで判定する。

### ElevatorID / HallCallID

```go
type ElevatorID string
type HallCallID string
```

空文字検証は `New*` で行う。

### Direction

```go
type Direction string

const (
    DirectionUp   Direction = "up"
    DirectionDown Direction = "down"
    DirectionIdle Direction = "idle"
)

func (d Direction) IsMoving() bool { return d == DirectionUp || d == DirectionDown }
```

### DoorState

```go
type DoorState string

const (
    DoorStateOpen    DoorState = "open"
    DoorStateOpening DoorState = "opening"
    DoorStateClosed  DoorState = "closed"
    DoorStateClosing DoorState = "closing"
)
```

### OperationState

```go
type OperationState string

const (
    OperationStateRunning     OperationState = "running"
    OperationStateStopped     OperationState = "stopped"
    OperationStateMaintenance OperationState = "maintenance"
)
```

### HallCallStatus

`waiting` は「登録済みだが引き受ける号機が居ない」状態。新規受付では発生せず、
割当先が停止して代わりも居ないときだけ現れる（`docs/behavior.md` §1.3, §3.4）。

```go
type HallCallStatus string

const (
    HallCallStatusWaiting  HallCallStatus = "waiting"
    HallCallStatusAssigned HallCallStatus = "assigned"
    HallCallStatusServed   HallCallStatus = "served"
    HallCallStatusCanceled HallCallStatus = "canceled"
)
```

### stops（停止要求）

ある時点で号機が応じるべき停止要求の全体。`Elevator` が tick のたびに組み立てる。

```go
type hallStop struct{ floor Floor; direction Direction }

type stops struct {
    car  floorSet    // かご内の行先
    hall []hallStop  // 割当済みのホール呼び（集約が導出）
}

func (s stops) heading(p Floor, d Direction) Direction             // 次に向かう方向
func (s stops) dueAt(p Floor, d Direction) (depart Direction, due bool) // p で扉を開けるか、開けるなら出発方向
```

`floorSet` は重複を持たない階の集合（`add` / `remove` / `has` / `sorted`）。

### BuildingSpec

```go
type BuildingSpec struct{ minFloor, maxFloor Floor }

func NewBuildingSpec(min, max Floor) (BuildingSpec, error)  // min < max を要求
func (b BuildingSpec) Contains(f Floor) bool
func (b BuildingSpec) CanCall(f Floor, d Direction) bool    // 最上階 up / 最下階 down を弾く
```

---

## 6. Entity: Elevator

```go
type Elevator struct {
    id             ElevatorID
    currentFloor   Floor
    direction      Direction
    doorState      DoorState
    operationState OperationState
    carCalls       floorSet // かご内で押された行先だけ
    returning         bool   // 停止要求が無く、ホーム階へ回送中
    holdOpen          bool   // 「開」ボタン保持中。move も自動閉扉もしない
    doorDwell         int    // 自動閉扉までに扉を開いたまま残す tick 数
    homeFloor         Floor  // 自動帰還の対象階。既定は initialFloor
    autoReturnEnabled bool
}
```

### 責務（自分自身の状態遷移のみ）

- `pressCarButton(Floor)` — かご内の行先追加（同階なら即時開扉、`running` 以外なら拒否）
- `answerHallCallHere(Floor, Direction)` — 割り当てられたホール呼びに、いま居る階でそのまま応じられるなら応じて出発方向を約束する
- `advanceOneTick(hallStops)` — 1 tick 分の状態遷移（dwell 消費 → 自動閉扉と方向の決め直し → 停止判定 → 1 階移動 or 回送）
- `setOperationState` — 運転状態の変更。`running` を離れると進行方向の約束を消す
- `openDoor()` / `closeDoor()` — 「開」「閉」ボタン。dwell を 0 に戻して hold-open を切り替える
- 停止判定と方向の決定は `route.go` の `stops` に委ねる

`direction` は「動いている向き／次に出発する向き」。回送中（`returning`）は動いていても
誰も乗せていないので、配車と停止判定では idle として扱う（`committedDirection`）。

状態を変えるメソッドはすべて非公開。集約外（usecase など）から `ElevatorBank` を経由せずに
号機や呼びを書き換えると、割当・イベント発行などの集約不変条件を迂回できてしまうため、
コンパイル時に塞いでいる。`HallCall` の遷移メソッドも同様。

`doorDwell` と `holdOpen` は別概念。前者は到着後に自動で閉まるまでの猶予（tick 数）、
後者は「閉」が押されるまで無期限に開けておく意思表示。

`ElevatorBank` をまたがる判断（割当・重複検知）は持たせない。

### Tick の状態遷移仕様

優先順は `docs/behavior.md` §4.1 を参照（一次ソースを 1 か所にするため、ここには写さない）。

ドア開閉を 1 段階遷移 (`opening` → `open` → `closing` → `closed`) にするか即時にするかは MVP の選択。**MVP では即時 (`open`/`closed` の 2 値)** で開始し、後でリッチ化する。

---

## 7. Entity: HallCall

```go
type HallCall struct {
    id                 HallCallID
    floor              Floor
    direction          Direction      // up / down のみ（idle 不可）
    status             HallCallStatus
    assignedElevatorID *ElevatorID
}
```

### ふるまい

- `assignTo(ElevatorID)` — `assigned` に遷移
- `markServed()` — `served` に遷移
- `cancel()` — `served` 以外なら `canceled`（`served` は不変）

---

## 8. Aggregate Root: ElevatorBank

```go
type ElevatorBank struct {
    spec      BuildingSpec
    elevators map[ElevatorID]*Elevator
    hallCalls map[HallCallID]*HallCall
    policy    DispatchPolicy
}
```

### 公開メソッド（API ⇄ UseCase 経由で呼ばれる）

| メソッド                                              | API 対応                               |
|---------------------------------------------------|--------------------------------------|
| `PressHallButton(id, floor, dir) (*HallCall, error)` | `POST /floors/{floor}/hall-calls`      |
| `PressCarButton(elevatorID, dest) error`           | `POST /elevators/{id}/car-calls`       |
| `AdvanceOneTick()`                                | `POST /simulation/tick`                |
| `VisibleElevatorsFrom(floor) ([]VisibleElevator, error)` | `GET /floors/{floor}/elevators`        |

### `PressHallButton` の手続き

```text
1. BuildingSpec.CanCall で範囲・方向を検証
2. 同じ (floor, direction) で active な呼びがあれば既存を返す（冪等）
3. 新規 HallCall を作成
4. DispatchPolicy.SelectElevator で割当先を決定
5. HallCall.assignTo。号機がその階に居てすぐ応じられるなら、その場で served まで進める
6. hallCalls に登録
```

### `AdvanceOneTick` の手続き

（下記 3 段階のあと、完了済み HallCall を直近 `maxCompletedHallCalls` 件に切り詰める。
完了済みは参照用の履歴でしかなく、残し続けると tick ごとの走査とメモリが稼働時間に
比例して増えるため。）

```text
1. reassignHallCalls()
   割当先が応答できない（非 running / 「開」保持で他階に留まる）active HallCall を振り直す。
   候補が無ければ waiting に戻して保持
2. すべての Elevator に advanceOneTick を委譲
3. assigned な HallCall について「割当エレベーターが該当階で開扉し、出発方向が呼びと合う」なら markServed
```

1 を号機の移動より先に置くのは、振り直した号機がその tick から動き出せるようにするため。
詳細は `docs/behavior.md` §3.4。

---

## 9. Domain Service: DispatchPolicy

配車アルゴリズムは差し替え可能にする。

```go
type DispatchPolicy interface {
    SelectElevator(call HallCall, elevators []*Elevator) (*Elevator, error)
}
```

### 実装: NearestAvailableElevatorPolicy

`running` のエレベーターを候補に、**進行方向の整合 → 距離最小 → idle 優先 → `ElevatorID` 昇順**
の順で決定論的に選ぶ。整合の定義と全ルールは `docs/behavior.md` §3.2。候補なしなら `ErrNoAvailableElevator`。

同階で逆方向の呼びを背負っている号機の除外は policy ではなく集約側（`dispatchCandidates`）で行う。
policy は純粋関数に保ち、ログから配車決定が再現できるようにしている。

将来候補: 待ち時間最小化、混雑度（抱えている停止要求の量）考慮、SCAN/LOOK による先読み。

---

## 10. Read Model: 可視状態

API レスポンス用の派生モデル。Domain Entity ではなく **Read Model** として分離する。

理由: UI 都合で変わりやすく、内部状態と必ずしも 1:1 ではない。

```go
type VisibleElevatorStatus string

const (
    VisibleStatusArrived     VisibleElevatorStatus = "arrived"
    VisibleStatusApproaching VisibleElevatorStatus = "approaching"
    VisibleStatusPassing     VisibleElevatorStatus = "passing"
    VisibleStatusAway        VisibleElevatorStatus = "away"
    VisibleStatusUnavailable VisibleElevatorStatus = "unavailable"
)

type VisibleElevator struct {
    ElevatorID     ElevatorID
    CurrentFloor   Floor
    Direction      Direction
    DoorState      DoorState
    OperationState OperationState
    VisibleStatus  VisibleElevatorStatus
}
```

### VisibleStatus の判定

```text
operationState != running              → unavailable
currentFloor == viewer && doorState=open → arrived
direction=up   && currentFloor < viewer → approaching
direction=down && currentFloor > viewer → approaching
currentFloor == viewer (上記以外)         → passing
それ以外                                  → away
```

---

## 11. Repository

`domain/elevator` に Interface を置く。実装は `infrastructure/persistence/memory` 等。

```go
type ElevatorBankRepository interface {
    Find(ctx context.Context) (*ElevatorBank, error)
    Save(ctx context.Context, bank *ElevatorBank) error
}
```

MVP では「建物 1 棟」前提で ID なし。複数棟対応時に `BuildingID` を導入する。

---

## 12. UseCase

「API 操作 1 個 = UseCase 1 個」で対応させる。

型名は `UseCase` サフィックスを付けず、操作名そのまま（`usecase.PressHallButton` 等）にしている。

| UseCase                | Input (DTO)                                      | Output (DTO)               |
|------------------------|--------------------------------------------------|--------------------------|
| `PressHallButton`      | `{Floor int, Direction string}`                   | `{CallID, Floor, Direction, Status, AssignedElevatorID, CreatedAt}` |
| `PressCarButton`       | `{ElevatorID string, DestinationFloor int}`       | `error` のみ（成功時は値なし）  |
| `AdvanceTick`          | なし                                               | `{Tick, []ElevatorSnapshot, []DomainEvent}` |
| `GetState`             | なし                                               | `{Tick, []ElevatorSnapshot}`（tick を進めない） |
| `GetVisibleElevators`  | `{Floor int}`                                     | `{Floor, []VisibleElevatorOutput}` |
| `ResetSimulation`      | `{FloorRange?, []ElevatorInit?}`（省略時は既定値）      | `{FloorRange, []ElevatorInit}` |
| `PatchElevator`        | `{ElevatorID, CurrentFloor?, Direction?, DoorState?, OperationState?, HomeFloor?, AutoReturnEnabled?}` | `ElevatorSnapshot` |
| `OpenDoor` / `CloseDoor` | `elevatorID string`                             | `ElevatorSnapshot`        |
| `CancelHallCall`       | `{CallID string}`                                 | `error` のみ              |

UseCase の責務:

1. Repository から Aggregate を取得
2. 入力 DTO を VO に変換
3. ドメインメソッドを呼ぶ
4. Repository に保存
5. 出力 DTO に変換

ドメインルールは UseCase に書かない。

> **HTTP レスポンス組み立て**: `PressCarButton` のように出力 DTO を持たない UseCase でも、HTTP 層では固定形式 (`{elevatorId, destinationFloor, status: "accepted"}` 等) のレスポンスを返す。これは Presenter / Handler の責務として組み立て、UseCase 自体には持ち込まない。

---

## 13. エラー定義

```go
var (
    ErrInvalidFloor             = errors.New("invalid floor")              // 範囲外階（hall / car 共通）
    ErrInvalidElevatorID        = errors.New("invalid elevator id")
    ErrInvalidHallCallDirection = errors.New("invalid hall call direction") // 最上階 up / 最下階 down / idle 等の方向違反
    ErrInvalidDestinationFloor  = errors.New("invalid destination floor")
    ErrInvalidDirection         = errors.New("invalid direction")           // PATCH の direction 検証
    ErrInvalidDoorState         = errors.New("invalid door state")          // PATCH の doorState 検証（open / closed のみ許可）
    ErrInvalidOperationState    = errors.New("invalid operation state")     // PATCH の operationState 検証
    ErrElevatorNotFound         = errors.New("elevator not found")
    ErrElevatorAlreadyExists    = errors.New("elevator already exists")     // reset 入力の重複 ID
    ErrTooManyElevators         = errors.New("too many elevators")          // MaxElevators (16) 超過
    ErrElevatorNotRunning       = errors.New("elevator is not running")
    ErrNoAvailableElevator      = errors.New("no available elevator")
    ErrInvalidBuildingSpec      = errors.New("invalid building spec")       // min >= max / MaxFloors (200) 超過
)
```

`interface/http` 層で `docs/api.md` §1 のエラーコードへマッピングする。

| Domain Error                  | HTTP code             | HTTP status |
|------------------------------|-----------------------|-------------|
| `ErrInvalidFloor` / `ErrInvalidDestinationFloor` | `OUT_OF_RANGE`        | 400         |
| `ErrInvalidHallCallDirection` | `INVALID_DIRECTION`   | 400         |
| `ErrInvalidDirection`         | `INVALID_REQUEST`     | 400         |
| `ErrInvalidDoorState`         | `INVALID_REQUEST`     | 400         |
| `ErrInvalidOperationState`    | `INVALID_REQUEST`     | 400         |
| `ErrElevatorAlreadyExists`    | `INVALID_REQUEST`     | 400         |
| `ErrTooManyElevators`         | `INVALID_REQUEST`     | 400         |
| `ErrElevatorNotFound`         | `ELEVATOR_NOT_FOUND`  | 404         |
| `ErrElevatorNotRunning` / `ErrNoAvailableElevator` | `INVALID_STATE`       | 409         |

現在階を行き先指定した Car Call はエラーではなく即時開扉で受け付ける
（`docs/behavior.md` §5）。専用のエラーコードは持たない。

---

## 14. Domain Event

`ElevatorBank` が集約内で溜め、`DrainEvents()` で取り出す。UseCase が drain して出力 DTO に載せ、
HTTP / SSE へ流す。`EventName()` の文字列はそのまま API 上の event type になるため、変更は公開契約の破壊。

```go
type DomainEvent interface{ EventName() string }

type HallCallRequested struct{ CallID HallCallID; Floor Floor; Direction Direction; ElevatorID ElevatorID } // hall_call.requested
type HallCallServed    struct{ CallID HallCallID; Floor Floor; ElevatorID ElevatorID }                      // hall_call.served
type HallCallCanceled  struct{ CallID HallCallID }                                                          // hall_call.canceled
type HallCallReassigned struct{ CallID HallCallID; Floor Floor; Direction Direction; ElevatorID ElevatorID } // hall_call.reassigned
type CarCallRequested  struct{ ElevatorID ElevatorID; Floor Floor }                                         // car_call.requested
type ElevatorArrived   struct{ ElevatorID ElevatorID; Floor Floor }                                         // elevator.arrived
type ElevatorStateChanged struct{ ElevatorID ElevatorID; From, To OperationState }                          // elevator.state_changed
```

割当は `HallCallRequested.ElevatorID` に含めるので、`HallCallAssigned` は別イベントにしていない
（`PressHallButton` が受付と同時に割当まで進める設計のため）。`HallCallReassigned` の
`ElevatorID` が空文字なら「引き受けられる号機が無く waiting に戻った」ことを表す
（API では `elevatorId` フィールドごと省略される）。drain は破壊的で、
イベントはその tick の HTTP レスポンスと SSE にだけ現れる（`docs/behavior.md` §4.3）。

---

## 15. API ⇄ UseCase ⇄ Domain 対応表

| API                                    | UseCase                  | Domain メソッド                         |
|----------------------------------------|--------------------------|---------------------------------------|
| `GET /floors/{floor}/elevators`        | `GetVisibleElevators`    | `ElevatorBank.VisibleElevatorsFrom`   |
| `POST /floors/{floor}/hall-calls`      | `PressHallButton`        | `ElevatorBank.PressHallButton`        |
| `POST /elevators/{id}/car-calls`       | `PressCarButton`         | `ElevatorBank.PressCarButton`         |
| `PATCH /elevators/{id}`                | `PatchElevator`          | `ElevatorBank.PatchElevator`          |
| `POST /elevators/{id}/doors/open`      | `OpenDoor`               | `ElevatorBank.OpenDoor`               |
| `POST /elevators/{id}/doors/close`     | `CloseDoor`              | `ElevatorBank.CloseDoor`              |
| `POST /elevators/{id}/stop` ・ `/resume` | `PatchElevator`        | `ElevatorBank.PatchElevator`（`operationState` のみ指定） |
| `DELETE /hall-calls/{callId}`          | `CancelHallCall`         | `ElevatorBank.CancelHallCall`         |
| `POST /simulation/tick`                | `AdvanceTick`            | `ElevatorBank.AdvanceOneTick`         |
| `POST /simulation/reset`               | `ResetSimulation`        | `NewElevatorBank`                     |
| `GET /events`（SSE 初期状態）             | `GetState`               | 読み取りのみ（tick を進めない）             |
| `GET /elevators`                       | `ListElevators`          | `ElevatorBank.Elevators`              |
| `GET /elevators/{id}`                  | `GetElevator`            | `ElevatorBank.Elevator`               |
| `POST /elevators`                      | `AddElevator`            | `ElevatorBank.AddElevator`            |
| `GET /hall-calls`                      | `ListHallCalls`          | `ElevatorBank.HallCalls`（絞り込みは UseCase） |
| `GET /floors/{floor}/hall-calls`       | `ListFloorHallCalls`     | `ElevatorBank.HallCalls` + `Spec.Contains` |

---

## 16. 責務サマリ

| 層                | 責務                                                                  |
|-----------------|----------------------------------------------------------------------|
| Handler         | path/JSON の入出力、エラー → HTTP ステータス変換                              |
| UseCase         | Repository 経由のロード/保存、DTO ⇄ VO 変換、ドメインメソッド呼び出し                |
| Aggregate Root  | 集約全体の整合性、複数 Entity をまたぐ振る舞い（配車・重複検知・tick 集約）           |
| Entity          | 自分自身の状態遷移（Elevator のドア・移動、HallCall の status 遷移）              |
| Value Object    | 不変な値、自己バリデーション、ドメイン的な小さな振る舞い                            |
| Domain Service  | 単一 Entity に収まらないアルゴリズム（DispatchPolicy）                            |
| Repository      | 永続化の抽象化（Find/Save）                                                 |
| Read Model      | 表示用の派生モデル（VisibleStatus 等）                                       |

---

## 17. 実装スコープ

実装済み:

```text
VO:        Floor, ElevatorID, HallCallID, Direction, DoorState,
           OperationState, HallCallStatus, BuildingSpec, stops（停止要求と方向の規則）
Entity:    Elevator, HallCall
Root:      ElevatorBank
Service:   DispatchPolicy + NearestAvailableElevatorPolicy
Repo:      ElevatorBankRepository (memory 実装)
Read:      VisibleElevator, VisibleElevatorStatus
Event:     DomainEvent 6 種（§14）
UseCase:   PressHallButton / PressCarButton / AdvanceTick / GetVisibleElevators /
           GetState / ResetSimulation / PatchElevator / OpenDoor / CloseDoor /
           CancelHallCall / ListElevators / GetElevator / AddElevator /
           ListHallCalls / ListFloorHallCalls
Handler:   API §4.2 の 16 本すべて
```

未実装:
- ドアの多段遷移 (`opening`/`closing`)
- 複数棟対応 (`BuildingID`)
- 待ち時間最小化・混雑度考慮の配車（進行方向の整合は実装済み。§9）

---

## 18. 旧 `elevator/` パッケージからの移行（完了）

トップ階層にあった旧 `elevator` パッケージは本設計へ置き換え済み。以下は移行内容の記録。

| 既存                                              | 本設計                                              |
|------------------------------------------------|-------------------------------------------------|
| `package elevator` がトップ階層                       | `internal/domain/elevator` 配下に移動                  |
| `Direction` が `int` (`DirNone/Up/Down`)         | `string` 化（API JSON と直結）                       |
| `Floor` は `int` の裸                              | `Floor` VO 化                                     |
| `InMemoryElevator` が `Elevator` インターフェースを実装    | `Elevator` を Entity 化、`ElevatorBank` を Aggregate Root に             |
| ドア状態 / 運行状態が未表現                                 | `DoorState` / `OperationState` を導入                 |
| `HallCall` / 停止要求が概念として存在しない                 | `HallCall` を Entity に、停止要求を `stops` として明示化  |
| 範囲外検証は `FloorRange.Contains`                    | `BuildingSpec.Contains` / `CanCall` に集約          |

`internal/domain/elevator` を新設して移行し、旧 `elevator/` パッケージは削除した。
