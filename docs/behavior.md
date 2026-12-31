# Elevator 振る舞い仕様

`docs/api.md` (API) / `docs/domain.md` (ドメイン構造) の補完。実装前に確定すべき**動的な振る舞い**を定義する。

> 既出の項目（エラー → HTTP マッピング、UseCase DTO、Repository、VisibleStatus、Domain Event）は本書では繰り返さない。

## 1. 状態遷移表

エレベーターは状態機械なので、コードより先にここを固定する。

### 1.1 Elevator (操作 + tick)

号機が応じる **停止要求** は 2 種類ある（§2）。

- かご内の行先（`carCalls`）: 号機自身が持つ
- 割り当てられたホール呼び: 号機は持たない。集約が「この号機に `assigned` な呼び」から tick ごとに導出して渡す

「現在状態」は `(operationState, direction, doorState, 停止要求の有無)` の組合せで考える。

| 現在状態                         | イベント                              | 次状態                                    | 備考 |
|--------------------------------|-------------------------------------|-----------------------------------------|------|
| `running, *, closed`            | かご内で `f != current` を押す          | 変化なし（`carCalls` に `f` が入る）          | 方向は次の tick で決まる |
| `running, *, *`                 | かご内で `f == current` を押す          | `running, *, open`                       | 即時開扉。`carCalls` には入らない |
| `running, *, closed, 要求あり`    | `tick`（いまの階が停止対象）             | `running, 出発方向, open`                  | 動かずに開扉。§2.2 |
| `running, *, closed, 要求あり`    | `tick`                               | `running, up/down, closed` で 1 階移動     | 向かう方向は §2.1 |
| `running, *, closed, 要求あり`    | `tick`（移動先が停止対象）              | `running, 出発方向, open`                  | 開扉。その階のかご内行先を消す。出発方向は §2.3 |
| `running, *, open, *`           | `tick`（dwell 残あり）                 | `running, *, open` で dwell--             | 扉開きの直後の tick は dwell を消費して閉じない |
| `running, *, open, *`           | `tick`（dwell 0）                     | `running, 決め直した方向, closed`           | 自動閉扉。残りの停止要求から方向を決め直す（§2.3） |
| `running, *, closed, 要求なし`    | `tick`（自動帰還オン & 非ホーム階）       | `running, up/down, closed` で 1 階回送      | ホーム階は停止要求に積まない（§2.4） |
| `running, *, closed, 要求なし`    | `tick`                               | `running, idle, closed`                  | 待機 |
| `running`                       | 運転状態を `stopped` / `maintenance` に | `stopped` / `maintenance`, `idle`         | 進行方向は消える。かご内の行先は残る |
| `stopped` / `maintenance`       | `tick`                               | 変化なし                                  | 動かない |
| `stopped` / `maintenance`       | かご内で行先を押す                      | エラー                                    | API 層で 409 |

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

serve 判定は方向を見る。扉を開けている号機は出発方向を 1 つ約束しており（§2.3）、
その方向の呼びだけを消化する。逆方向の呼びは `assigned` のまま停止要求として残り、
号機が先の用事を済ませて折り返してきたときに消化される。停止要求を割当から導出して
いるので、方向を見ても呼びが詰まることはない（号機は消化するまでその階を目指し続ける）。
「開」保持で号機が動けない間に応じられなくなった呼びは、再割当で他号機へ回す（§3.4）。

---

## 2. 停止と方向

号機が応じる停止要求は「かご内の行先」と「割り当てられたホール呼び（階 + 方向）」。
ホール呼びの方向は停止判定に使う。下へ行きたい人を上行きのかごに乗せないためである。

停止要求を号機側に写して持たない理由: 写しを持つと、呼びの取消・再割当のたびに
二重管理がずれ、消えた呼びの階に止まる・押していない行先ボタンが点く、といった
ことが起きる。割当（`HallCall.assignedElevatorID`）を唯一の事実にしている。

### 2.1 向かう方向（`stops.heading`）

```text
進行中（up / down）: その方向の先に停止要求が残っていれば、同じ方向
                    無ければ反転。どちらにも無ければ idle
idle             : 最も近い停止要求の方向。同距離は上
```

「先に残っているか」はホール呼びの方向を問わない。逆方向の呼びも、最も先にある
ものは折り返し点として迎えに行く。

### 2.2 どの階で扉を開けるか（`stops.dueAt`）

d 方向で階 p に差しかかったとき:

| p にある停止要求       | 扉を開けるか |
|---------------------|------------|
| かご内の行先           | 開ける |
| d 方向のホール呼び      | 開ける |
| 逆方向のホール呼び      | 先に停止要求が無いときだけ開ける（そこで折り返す）。あるうちは通過し、戻りで拾う |

idle の号機は、いまの階の停止要求すべてに応じる。

### 2.3 出発方向の約束

扉を開けている間、号機は次に出発する方向を 1 つ約束する。同じ階のホール呼びのうち、
その方向のものだけをこの停止で消化する（§1.3、§3.1）。

```text
同方向のホール呼びに応じた            → その方向
先に停止要求が残っている              → 進行方向のまま
逆方向のホール呼びで折り返した         → 逆方向
先には無く、逆側に停止要求がある       → 逆方向（着いた時点で反転する）
どこにも停止要求が無い               → idle（どちらの呼びも受けられる）
```

約束は扉が閉まるとき（自動閉扉・「閉」ボタンとも）と、運転再開のときに決め直す。ホール呼びに応じて方向を約束したのに行先が押され
なかった場合、約束を残すと用事の無い方向へ向き続けて逆方向の呼びを断ってしまう。

### 2.4 自動帰還

停止要求が無く、自動帰還オンでホーム階に居ない号機は、tick ごとにホーム階へ 1 階
回送する。ホーム階は停止要求として積まず毎回導出するので、回送中にホーム階を変えれば
新しい階へ向かい、自動帰還を切ればその場で止まる。ホーム階に着いたら扉を開けて閉じる。

回送中は `direction` が動いている向きを示すが、誰も乗せていないので配車上は idle の
号機と同じに扱う（§3.2）。停止要求が入れば回送をやめてそちらへ向かう。

### 2.5 例

```text
current=3, 上昇中, かご内={2, 5, 7}
  5 → 7 → 2（反転後）

current=5, 上昇中, かご内={2, 4}（上に用事なし）
  4（反転後、近い方から）→ 2

current=5, idle, かご内={2, 7}
  7（距離 2、近い方）→ 2

current=4, 上昇中, かご内={9}, ホール呼び=(6, 下)
  6 は通過 → 9（着いた時点で出発方向は下）→ 6（下の呼びを消化）

current=2, idle, ホール呼び=(5, 下), (8, 下)
  5 は通過 → 8（折り返し点）→ 5
```

### 実装メモ

規則は `route.go` の `stops` にまとめてある。`Elevator.advanceOneTick(hall)` は、
集約が `hallStopsOf` で導出したホール呼びと自分の `carCalls` から `stops` を組み立てて
判定する。

---

## 3. 配車ポリシー: NearestAvailableElevatorPolicy

### 3.1 候補フィルタ（policy 適用前に集約側で除外）

同階で逆方向の呼びを既に背負っている号機は候補から外す。「上ボタンで開いた
号機が続けて下ボタンも飲み込む」のを防ぐ。

1. その号機に **同階の逆方向 active call** が既にアサインされている → 除外
2. その号機が **その階で扉を開けていて、逆方向への出発を約束している**（§2.3）→ 除外

3. その号機が **「開」保持（hold-open）で他階に留まっている** → 後回し。閉が押される
   まで動かないので、動ける（running かつ保持で足止めされていない）号機が他に居る
   限り候補から外す。動ける号機が 1 台も無いときだけ候補に戻し、受付は拒否せず
   閉を待たせる。保持している階そのものの呼びは、扉が開いているので普通に取る

候補が空になったら policy は `ErrNoAvailableElevator` を返す（API 層で 409）。
1 号機運用で同階の up/down を同時押しした場合の 2 回目はこれで弾かれる。
扉が閉じれば約束は決め直されるので（§2.3）、次 tick 以降に押し直せば取れる。

### 3.2 選択ルール（順に適用）

1. `operationState == running` のエレベーターのみ候補
2. 進行方向と呼び方向が整合する号機を優先（`directionCompatible`）。idle とホーム階へ
   回送中の号機は常に整合
3. `|currentFloor - call.floor|` が最小のものを選ぶ
4. 同距離が複数 → idle（回送中を含む）を優先
5. それでも複数 → `ElevatorID` の文字列昇順で先頭
6. 候補なし → `ErrNoAvailableElevator`

### 3.3 その場で応じる

割り当てた号機がすでに呼びの階に居て、約束している方向が呼びと合う（または idle）
なら、tick を待たずにその場で扉を開けて `served` にし、出発方向を呼びの方向に約束する。
次の tick まで待つと、閉まりかけの扉を取りこぼす。逆方向に約束済みなら応じず、呼びは
停止要求として残る。

### 3.4 割当先が応答できなくなったときの再割当

実機の群管理は号機が休止すると抱えていた呼びを他号機へ振り直す。同じ振る舞いを
`AdvanceOneTick` の先頭（§4.1 の 1.）で行う。「応答できない」は次のいずれか:

- 割当先が非 running（または未割当）
- 割当先が「開」保持中で、その呼びに応じられない。他階の呼び、または保持している階の
  約束と逆方向の呼び（閉が押されるまで動かず、出発方向の約束も変わらない）

```text
active な HallCall のうち、割当先が応答できないものについて:
  候補あり → 新号機に割当、hall_call.reassigned を発行（その場で応じられれば served まで）
  候補が現担当のまま（動ける号機が他に無い保持中）→ 何もしない
  候補なし → assigned なら waiting に戻し、hall_call.reassigned（elevatorId なし）を発行
             既に waiting なら何もしない（毎 tick のイベント連打を避ける）
```

- 呼び自体は消さない。ホールボタンは点灯したままで、号機が復帰・空き次第 tick で拾う
- 古い呼び（受付時刻の早い順）から振り直す。長く待っている呼びを先に拾うため
- 候補の絞り込みは新規受付と同じ `dispatchCandidates` → `DispatchPolicy`（§3.1, §3.2）
- 元の担当号機は、割当が外れた時点でその階へ向かう理由を失う。再開しても行かない
  （かご内で同じ階が押されていれば、その行先としては残る）
- 受付時に候補ゼロなら従来どおり 409 で呼びを作らない（§3.1）。「受理した呼びは消えない」と
  「応答できないなら受理しない」を両立させる割り切り

### 3.5 考慮しないこと

- 抱えている停止要求の量（混雑度）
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
2. 各 Elevator について Elevator.advanceOneTick(割当済みホール呼び) を実行
   - operationState != running → no-op
   - holdOpen                   → 扉開きのままその tick は何もしない
   - doorState == open & dwell>0 → dwell を 1 消費し、扉開きのまま終了
   - doorState == open & dwell=0 → 閉扉し、方向を決め直して終了（移動しない）
   - いまの階が停止対象           → 開扉して終了（移動しない）
   - 停止要求なし                → 自動帰還の対象なら 1 階回送、でなければ idle にして終了
   - それ以外                    → 向かう方向へ 1 階移動。着いた階が停止対象なら開扉（dwell リセット）
3. assigned 状態の HallCall について、割当号機が同階で扉を開けていて出発方向が合う → served
4. 完了済み（served / canceled）の HallCall を上限件数まで間引く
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

ドメインイベントは tick 時に drain される（破壊的なので、次の tick には現れない）。
auto-ticker の tick も手動 `POST /simulation/tick` も同じ `TickRunner` を通り、
tick の結果を SSE `/events` に配信する。手動 tick のイベントは HTTP レスポンスと
SSE の両方に載るので、UI のイベントログにも表示される。`TickRunner` が
「tick を進める → 配信する」を直列化しているため、両者が同時に走っても
SSE 上の tick の順序は入れ替わらない。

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
2. **停止要求と方向の規則**（§2。当初は `StopSchedule`、現在は `route.go` の `stops`）
3. **`Elevator` Entity** + `AdvanceOneTick` の状態遷移（§1.1, §4.1）
4. **`HallCall` Entity** (§1.3)
5. **`DispatchPolicy` / `NearestAvailableElevatorPolicy`** (§3)
6. **`ElevatorBank`** Aggregate Root（`PressHallButton` / `PressCarButton` / `AdvanceOneTick` / `VisibleElevatorsFrom`）
7. **`ElevatorBankRepository`** (memory + mutex, §6.1)
8. **UseCase 4 本** (`PressHallButton` / `PressCarButton` / `AdvanceTick` / `GetVisibleElevators`)
9. **HTTP Handler / Router**

各ステップで `docs/test-cases.md` のテストを先に書く（TDD）。
