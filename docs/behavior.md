# Elevator 振る舞い仕様

`docs/api.md` (API) / `docs/domain.md` (ドメイン構造) の補完。実装前に確定すべき**動的な振る舞い**を定義する。

> 既出の項目（エラー → HTTP マッピング、UseCase DTO、Repository、VisibleStatus、Domain Event）は本書では繰り返さない。

## 1. 状態遷移表

エレベーターは状態機械なので、コードより先にここを固定する。

### 1.1 Elevator (操作 + tick)

「現在状態」は `(operationState, direction, doorState, stopSchedule.IsEmpty())` の組合せで考える。

| 現在状態                                     | イベント            | 次状態                                 | 備考                  |
|--------------------------------------------|-------------------|--------------------------------------|---------------------|
| `running, idle, closed, empty`               | `addDestination(f)` (`f != current`) | `running, up/down, closed, {f}`         | `direction` を `f` の方向に決める |
| `running, idle, closed, empty`               | `addDestination(f)` (`f == current`) | `running, idle, open, empty`            | 即時開扉              |
| `running, *, closed, !empty`                 | `tick`            | `running, up/down, closed, !empty` で 1 階移動 | 到着前              |
| `running, *, closed, !empty`                 | `tick` (移動後到着) | `running, *, open, schedule\\{f}`        | 開扉、停止予定から削除   |
| `running, *, open, *`                        | `tick` (dwell 残あり) | `running, *, open, *` で dwell-- | 扉開きの直後の tick は dwell を消費して閉じない |
| `running, *, open, *`                        | `tick` (dwell 0)  | `running, *, closed, *`                 | dwell が尽きたら自動閉扉。schedule 空かつ自動帰還なしなら同 tick で direction も idle に戻す（出発方向コミット解除） |
| `running, idle, closed, empty`               | `tick` (自動帰還オン & 非ホーム階) | `running, up/down, closed, {homeFloor}` で 1 階移動 | 空き時にホーム階を schedule に積み直す |
| `running, *, closed, empty`                  | `tick`            | `running, idle, closed, empty`          | 待機                |
| `stopped`                                    | `tick` / 操作      | 変化なし                                | 一切受け付けない         |
| `maintenance`                                | 操作              | エラー                                  | API 層で 409         |

### 1.2 DoorState

MVP では 2 値（`open`/`closed`）。後でリッチ化する場合は同じ表に `opening`/`closing` を追加する。

```text
closed → open      (到着または同階指定で開扉。同時に dwell タイマー = 1 がセットされる)
open   → open      (dwell が残っていれば dwell-- のみで扉開きを維持)
open   → closed    (dwell が尽きたら次 tick で自動閉扉)
```

「開→閉」までに 1 tick の dwell を挟むことで、扉が開いた直後すぐに閉まる挙動を避ける。
`OpenDoor`（「開」ボタンによる hold-open）と `CloseDoor` は dwell をリセットして
即時開閉する（管理操作）。

### 1.3 HallCall

```text
waiting  → assigned  (DispatchPolicy で割当)
assigned → served    (割当エレベーターが該当階で開扉)
assigned → waiting   (割当先が応答できなくなり、代わりの号機も居ない。§3.4)
waiting  → canceled  (DELETE /hall-calls/{id})
assigned → canceled  (同上)
served   → (不変)
```

`PressHallButton` は受付時に即時 `assigned` まで進めるため、**新規受付で `waiting` になることはない**
（割当不可なら呼び自体を作らずエラー）。`waiting` が現れるのは登録後に割当先が停止し、
かつ引き受けられる号機が 1 台も無いときだけ。呼び自体は消さず、号機が復帰・空き次第
tick で再割当する。

serve 判定では方向は見ない。「同号機が同階の up と down の両方を抱える」事態は
`dispatchCandidates` のフィルタ（§3.1）で防いでおり、serve 側で重ねて方向を
ガードすると、SCAN 配車で号機が上昇途中に逆方向呼びの階を通過したとき call が
詰まる（実質「単独 down 呼びを 1 号機で取れない」regression を生む）。

---

## 2. 停止順序（StopSchedule の解釈）

`StopSchedule` は集合（重複排除のみ）。**「どの階を次に目指すか」は `Elevator` が現在方向と組み合わせて判定する**。

### 採用: 進行方向優先（SCAN ライク）

```text
direction == up   なら、現在階より上の最も近い停止階
direction == down なら、現在階より下の最も近い停止階
その方向に予定がなくなったら反転し、反対側で最も近い停止階を選ぶ
（端の階を選ぶと途中の停止予定階を通過してしまうため）
direction == idle なら、距離最小の停止階に向け方向を決定
```

### 例

```text
current=3, direction=up, schedule={2, 5, 7}
  next → 5 → 7 → 2 (反転後)

current=8, direction=down, schedule={3, 6, 10}
  next → 6 → 3 → 10 (反転後)

current=5, direction=up, schedule={2, 4}   (上に予定なし)
  next → 4 (反転後、近い方から) → 2

current=5, direction=idle, schedule={2, 7}
  next → 7 (距離 2、idle なら近い方) → 2
```

### 実装メモ

`StopSchedule.NextFloor(current, direction)` がこのロジックを担い、`Elevator.advanceOneTick()` が現在階と方向を渡して呼ぶ。`StopSchedule` は集合なので、選択のたびに階をソートしてから方向に沿って探す。

---

## 3. 配車ポリシー: NearestAvailableElevatorPolicy

### 3.1 候補フィルタ（policy 適用前に集約側で除外）

同階で逆方向の呼びを既に背負っている号機は候補から外す。「上ボタンで開いた
号機が続けて下ボタンも飲み込む」のを防ぐ。

1. その号機に **同階の逆方向 active call** が既にアサインされている → 除外
2. その号機が **その階で扉開きかつ逆方向にコミット中**（idle 同階受け入れ後の
   `direction` が反対方向）→ 除外

3. その号機が **「開」保持（hold-open）で他階に留まっている** → 後回し。閉が押される
   まで動かないので、動ける（running かつ保持で足止めされていない）号機が他に居る
   限り候補から外す。動ける号機が 1 台も無いときだけ候補に戻し、受付は拒否せず
   閉を待たせる。保持している階そのものの呼びは、扉が開いているので普通に取る

候補が空になったら policy は `ErrNoAvailableElevator` を返す（API 層で 409）。
1 号機運用で同階の up/down を同時押しした場合の 2 回目はこれで弾かれる。
扉が閉じれば `direction == idle` に戻るので（§1.1）、次 tick 以降に押し直せば取れる。

### 3.2 選択ルール（順に適用）

1. `operationState == running` のエレベーターのみ候補
2. 進行方向と呼び方向が整合する号機を優先（`directionCompatible`）
3. `|currentFloor - call.floor|` が最小のものを選ぶ
4. 同距離が複数 → `direction == idle` を優先
5. それでも複数 → `ElevatorID` の文字列昇順で先頭
6. 候補なし → `ErrNoAvailableElevator`

### 3.3 出発方向のコミット

idle 号機が同階の hall call を受け、`addDestination(current)` が即時開扉した
タイミングで、号機の `direction` を呼び方向に確定する。これがその後の §3.1 の
2 番目のフィルタの判定材料になる。

### 3.4 割当先が応答できなくなったときの再割当

実機の群管理は号機が休止すると抱えていた呼びを他号機へ振り直す。同じ振る舞いを
`AdvanceOneTick` の先頭（§4.1 の 1.）で行う。「応答できない」は次のいずれか:

- 割当先が非 running（または未割当）
- 割当先が「開」保持で他階に留まっている（閉が押されるまで動かない）

```text
active な HallCall のうち、割当先が応答できないものについて:
  候補あり → assignTo(新号機) + addDestination、hall_call.reassigned を発行
  候補が現担当のまま（動ける号機が他に無い保持中）→ 何もしない
  候補なし → assigned なら waiting に戻し、hall_call.reassigned（elevatorId なし）を発行
             既に waiting なら何もしない（毎 tick のイベント連打を避ける）
```

- 呼び自体は消さない。ホールボタンは点灯したままで、号機が復帰・空き次第 tick で拾う
- 候補の絞り込みは新規受付と同じ `dispatchCandidates` → `DispatchPolicy`（§3.1, §3.2）
- **停止した号機の `StopSchedule` からは対象階を消さない**。schedule は car call と
  hall call の由来を区別しないため、消すと同階の car call まで落ちる。結果として
  復帰後に 1 回だけ余分に停止するが、乗客を取りこぼすより安全側に倒している
- 受付時に候補ゼロなら従来どおり 409 で呼びを作らない（§3.1）。「受理した呼びは消えない」と
  「応答できないなら受理しない」を両立させる割り切り

### 3.5 考慮しないこと

- 既存の `StopSchedule` 量（混雑度）
- ドア開閉中の号機の不利
- 定員・積載（満員通過）
- 待ち時間や ETA の最小化（距離を階数差で近似している）

---

## 4. Tick セマンティクス

`POST /simulation/tick` 1 回 = 「1 状態遷移」。

### 4.1 1 tick で起きる順序

```text
1. ElevatorBank.reassignHallCalls()
   - 割当先が応答できない active HallCall を振り直す（§3.4）
   - 号機を動かす前に行うので、新しい割当先はこの tick から動き出す
2. 各 Elevator について Elevator.advanceOneTick() を実行
   - operationState != running → no-op
   - holdOpen                   → 扉開きのままその tick は何もしない
   - doorState == open & dwell>0 → dwell を 1 消費し、扉開きのまま終了
   - doorState == open & dwell=0 → 閉扉して終了（移動しない）
   - schedule empty (& autoReturn off or at home) → idle にして終了
   - schedule empty & autoReturn on & 非ホーム階 → home を schedule に積みフォールスルー
   - それ以外                    → 次目的階方向に 1 階移動。到着なら schedule から削除して開扉（dwell リセット）
3. ElevatorBank.markServedHallCalls()
   - assigned 状態の HallCall について、割当号機が同階で open → served
```

> ドア開閉と移動が同 tick で起きないことが重要（開扉直後に動かない）。

### 4.2 各操作のコスト

| 操作         | tick 数 |
|------------|--------|
| 1 階移動      | 1      |
| 開扉         | 0（到着 tick で同時に open） |
| 開状態の維持   | 1（dwell） |
| 閉扉         | 1（dwell 経過後の tick で closed） |

### 4.3 tick の進行方法

| 方式               | MVP   | 備考                                |
|------------------|------|-----------------------------------|
| API 手動 (`POST /simulation/tick`) | ✅   | テスト・デバッグ容易                  |
| 一定間隔の自動進行         | ✅   | `TICK_INTERVAL_MS`（既定 1000ms）。auto-ticker が tick → SSE `/events` へ配信 |

ドメインイベントは tick 時に drain され、その tick を進めた経路にのみ載る。
auto-ticker の tick は SSE に配信されるが、**手動 `POST /simulation/tick` の
イベントはその HTTP レスポンスにのみ含まれ、SSE には流れない**（drain 済みのため
次の auto tick にも現れない）。UI の Activity ログは SSE 経由のイベントだけを
蓄積するので、auto-ticker 稼働中に手動 tick を叩くとその分のイベントは UI に
表示されない。デバッグ用途の割り切りであり、仕様。

---

## 5. Building / Floor 制約（既定値）

`docs/domain.md` §5 の `BuildingSpec` に対する MVP の既定値と仕様判断。

| 項目                      | MVP 既定                |
|-------------------------|------------------------|
| `minFloor`              | `1`                     |
| `maxFloor`              | `10`                    |
| 地下階                    | 扱わない（VO 上は表現可能、`BuildingSpec` で弾く） |
| `floor == 0`             | 有効性は `BuildingSpec.Contains` のみが判断する（MVP 既定 `1..10` では暗黙に範囲外として弾かれる）。0 階を除外したい建物は `BuildingSpec` 側に「0 を含めない」バリエーションを後で導入する。 |
| 全エレベーターが全階に停止可能         | はい                     |
| スキップフロア / 専用号機         | なし                     |
| 最上階で `up` ホール呼び         | `ErrInvalidHallCallDirection` |
| 最下階で `down` ホール呼び        | `ErrInvalidHallCallDirection` |
| 現在階を行き先指定 (Car Call)    | 即時開扉（成功扱い）         |
| 現在階を行き先指定 (Hall Call)   | 通常通り受付（同階に止まる） |

> domain default は 1〜10。`main.go` が `FLOOR_MIN` / `FLOOR_MAX` を読んで `ResetSimulation` の既定値に渡すので、`FLOOR_MIN=-2 FLOOR_MAX=20` のように地下対応の建物へ起動時に差し替えられる。`POST /simulation/reset` の body でも上書きできる。

---

## 6. 並行制御

複数リクエストが同時に到着すると、`ElevatorBank` の状態が壊れる。インメモリ実装では UseCase 層で粗いロックをかける。

### 6.1 現行（インメモリ）

```text
各 UseCase が Lock → Find → 処理 → Save → Unlock を守る。
```

Repository ではなく UseCase 側に注入される `Locker`（`internal/infrastructure/sync` の mutex 実装）が担う。**全 UseCase が同一 instance を共有する**ので、auto-ticker の tick と HTTP リクエストが interleave しない。

### 6.2 将来（DB 永続化）

`ElevatorBank` に `version int` を持たせ、`Save` で楽観ロック (`UPDATE ... WHERE version = ?`)。失敗したら UseCase で再試行 or 409 を返す。

---

## 7. ID 生成

ドメインに直接 UUID 生成を書かず、`IDGenerator` をインターフェース化してテストで差し替え可能にする。

```go
// internal/usecase/id_generator.go
type IDGenerator interface {
    NewID() string
}
```

| ID 種別        | 生成方針                       |
|--------------|----------------------------|
| `ElevatorID`  | 設定 / Reset 時に固定（`ev-1`, `ev-2`） |
| `HallCallID`  | UUID v4 を `IDGenerator` で生成 |

UseCase は `IDGenerator` を依存に持ち、`PressHallButton` でのみ採番する。テストは固定値を返す `FakeIDGenerator` を使う。

---

## 8. 初期設定 / Reset

`POST /simulation/reset` の入力で全状態を作り直す。設定構造体は `domain` に置かず、UseCase 入力 DTO とする。

```go
type ResetSimulationInput struct {
    MinFloor      int
    MaxFloor      int
    Elevators     []ElevatorInit
}

type ElevatorInit struct {
    ID            string
    InitialFloor  int
}
```

### デフォルト（リクエスト省略時）

既定値は `main.go` が起動時 env から組み立てて `ResetSimulation` に注入する。body を空にした
`POST /simulation/reset`（UI のリセットボタン）と起動時の初期化はこの値を使う。

```text
minFloor = FLOOR_MIN        (既定 1)
maxFloor = FLOOR_MAX        (既定 10)
elevators: ELEVATOR_COUNT 台 (既定 2) を階範囲に等間隔配置
  - 1 台なら minFloor
  - 2 台なら両端
  - 3 台以上は端点を含む等間隔
  - id は ev-1, ev-2, … と採番
```

`doorOpenTicks` / `moveTicksPerFloor` は各 1 で固定し、設定化しない。リッチ化時に `SimulationConfig` を導入する。

---

## 9. 実装着手順（完了済みの記録）

`docs/api.md` §4.1 の利用者向け 4 本を作るための、内側からの実装順。以下は完了しており、
残っているのは参照系エンドポイント（同 §4.2 の 501 印）のみ。

1. **VO** (`Floor`, `Direction`, `DoorState`, `OperationState`, `HallCallStatus`, `BuildingSpec`)
2. **`StopSchedule`** + `nextFloor` ロジック（§2）
3. **`Elevator` Entity** + `AdvanceOneTick` の状態遷移（§1.1, §4.1）
4. **`HallCall` Entity** (§1.3)
5. **`DispatchPolicy` / `NearestAvailableElevatorPolicy`** (§3)
6. **`ElevatorBank`** Aggregate Root（`PressHallButton` / `PressCarButton` / `AdvanceOneTick` / `VisibleElevatorsFrom`）
7. **`ElevatorBankRepository`** (memory + mutex, §6.1)
8. **UseCase 4 本** (`PressHallButton` / `PressCarButton` / `AdvanceTick` / `GetVisibleElevators`)
9. **HTTP Handler / Router**

各ステップで `docs/test-cases.md` のテストを先に書く（TDD）。
