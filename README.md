# Frontage

盤面とカード効果を扱うGo製ゲームエンジン・サーバーです。C/C++向けのクライアントAPIは `lib/client/io` にあります。

## 本編のストーリーとCTF

ストーリーは殲滅戦、攻城戦、ボス戦の順に進みます。戦闘間は商人か祈りを選び、土地・建物・資材を持ち越せます。CTFは同じ端末で交代する2人用対戦です。[本編の実装計画](docs/frontage-implementation-plan.md)

```sh
go run ./cmd/frontage -mode story -seed 42
go run ./cmd/frontage -mode ctf -seed 42
```

開始時は `leader 番号` で、12種類の資材を代表するリーダーから1人を選びます。CTFでは両プレイヤーが順に選びます。リーダーはコアとして自分の土地にのみ移動でき、撃破されると敗北します。発動スキルは移動と同じ行動枠を使います。たとえばストーリーで `leader 9` を選び、開幕に `skill B3 foresight` と入力すると、未来のリーダーがカードを1枚引きます。

最初に `legal` を入力すると現在使える操作が表示されます。手札の番号と座標を指定する `play 1 A3`、駒を動かす `move A3 A2`、攻撃する `attack A2 A1`、建築家の `skill A3 build`、手番を終える `end` が使えます。CTFでダメージ・修復のカードを使う場合は、`play 1 B6 B4` のように発動元の味方ユニットと同じ戦線の対象を指定します。CTFの転移は同じ戦線の縦横2マス分までです。

リーダーごとに専用の初期デッキ14枚を使います。コアの下の土地と開始時の資材も、選んだリーダーの資材になります。初期手札は5枚で、CTFとリーダー戦（`duel`）では後から動くP2だけ1枚多い6枚です。各デッキには複数効果のカードが1枚入ります。たとえば「潮の帰港」は味方ユニットを転移させてからそのHPを3回復し、「七彩の跳躍」は転移、攻撃力＋1、ドロー1枚の順に処理します。

土地は自分の手番の開始時に、カードに記載された種類の資材を産出します。ストーリーの報酬や商人で他の資材の土地や「焔樹の番人」などの複数種類の土地を要求するカードを追加できます。プリマは資材の支払いに代用でき、召喚や発動に必要な土地は自分で所有する必要があります。

### AIと対戦

`-ai` を付けると、リーダー戦（`duel`）とCTFで、片方の陣営を強化学習で作った本番用モデル（`rl/models/`）が操作します。推論は純粋なGoで、PythonやGPUは要りません。

```sh
go run ./cmd/frontage -mode duel -ai
go run ./cmd/frontage -mode ctf -ai -ai-side 1 -ai-leader 9 -record vs-ai.jsonl
```

| フラグ | 既定値 | 内容 |
| --- | --- | --- |
| `-ai` | なし | AIと対戦します |
| `-ai-model` | `rl/models/<mode>.safetensors` | 使うモデル。指定すると `-ai` を省略できます。リポジトリ直下以外で実行するときに指定します |
| `-ai-side` | 2 | AIが操作する陣営。1で先手、2で後手です |
| `-ai-leader` | 0 | AIのリーダー番号。0はシードから無作為に選びます。モデルはリーダーを選ばないためです |

AIの手は `AI(P2) > move B2 B3` のように表示され、AIが手番を終えると盤面とあなたの手札が表示されます。AIの手札は表示されません。`-json` ではAIの手ごとに、`ai` に操作文字列が入った応答を1行出力します。`-record` にはAIの手も記録されます。AIが1手番に64回操作しても手番を終えない場合は、手番終了を送ります。

### リプレイ

```powershell
go run ./cmd/frontage -mode story -record match.jsonl
go run ./cmd/frontage -replay match.jsonl
```

`-record` で新しいファイルを作成し、初期状態と成功した操作後の状態を保存します。ストーリーの1手には、その操作に対するNPCの応答が含まれます。対局の途中で終了した場合も、記録済みの手まで再生できます。CTFと生成カードにも対応しています。

再生中は `next` と `prev` で前後に移動し、`goto 5` で5手目へ移動できます。0手目は記録開始時の状態です。`-replay match.jsonl -json` で、全手の `command` と `state` を順に出力できます。

### 学習用の生成カード

AIの学習とカード開発のために、CTFの両デッキをシードから生成したカードで組めます。生成カードの名前は `gen_001` のような意味を持たないキーで、生成した対戦の中にだけ存在します。AIはカード名ではなく、能力値、コスト、効果で判断することになります。

```sh
go run ./cmd/frontage -mode ctf -seed 42 -generated-cards
```

Goからは `maingame.NewWithRules(maingame.CTF, seed, maingame.Rules{CardGeneration: &config})` で指定します。`DefaultCardGeneration()` の既定値は次のとおりです。ストーリーでは生成カードを使えません。

| 設定 | 既定値 | 内容 |
| --- | --- | --- |
| `DeckSize` | 0 | デッキ枚数。0は初期デッキと同じ14枚 |
| `ImplementedShare` | 0.4 | 土地以外の枠のうち、デッキの色の実装済みカードを入れる割合 |
| `OffCurveShare` | 0.3 | コスト曲線から1か2ずらして、強すぎるか弱すぎる値段を付ける割合 |
| `UnstableDeckShare` | 0.1 | 土地とカードの色を無関係に選ぶ、事故の多いデッキの割合 |

コストは実装済みカードから求めたコスト曲線で決めます。ユニットは `-1.63 + 0.37×HP + 0.64×攻撃力 + 0.97×(射程-1)` で、建設能力は+1.5、必要な土地1種類につき-0.25です。ダメージは `(値-0.5)/1.5`、回復は `(値-1)/2`、ドローは `枚数/2`、攻撃力上昇は `1.25×値`、転移と再行動は1です。複数効果は各効果の合計に、2つ目以降の効果1つにつき0.6を足します。実装済みカードとの差は平均0.23で、最も大きいのは「霧渡り」の1.5です。

### 強化学習（PPO＋CNN）

CTFとリーダー戦（`duel`）をPPOの自己対戦で学習します。モードごとに別のモデルを学習します。Goが多数の対戦を並列に進め、Pythonのネットワークが合法手を1つ選びます。観測にはカード名やキーを一切含めないため、未知の生成カードでもそのまま評価できます。

| 場所 | 役割 |
| --- | --- |
| `internal/maingame/observe.go` | 手番側から見た観測と合法手の符号化 |
| `internal/rlenv` | 対戦の一括実行。自己対戦、貪欲Bot、ランダムBotを選べます |
| `lib/rl` | Pythonから呼ぶDLL（`build/frontage-rl.dll`） |
| `rl/frontage_rl` | ctypesバインディング、モデル、PPO、評価、速度計測 |

観測は次の4つです。後手番では盤面を180度回転し、どちらの陣営も自陣が下、攻める城が左上に来るようにします。資材は「自分のリーダー色、相手のリーダー色、残り」の順に並べ替えます。

- 盤面 70ch×7×7：有効マス、自陣、両方の城、座標、両陣営の土地と収入、防壁、駒（HP、最大HP、攻撃力、強化量、射程、移動距離、行動可否、リーダー、スキルの種類）
- 全体 270次元：手番数、資材、収入、手札・山札・墓地の枚数、建設数、リーダーのスキル、自分の山札に残るカードの平均特徴
- 手札 8枚×129次元：種類、資材別コスト、必要な土地、支払えるか、能力値、スキル、産出資材、効果（7種類の対象×6種類の効果の量）。単体の魔法も同じ効果の表で表します
- 合法手：種類、手札番号、発動元のマス、対象のマス、スキル番号

ネットワークは盤面を残差CNN、手札を共有MLPで処理し、各合法手を発動元と対象のマスの特徴、使うカードの埋め込み、手の種類から採点します。報酬は勝ち+1、負け-1、引き分け0です。既存AIの評価関数を `tanh(score/20)×0.3` のポテンシャルとして報酬整形にも使います。この整形は最適な方策を変えません。対戦相手は、自己対戦が68%、過去の自分（スナップショット）が25%、貪欲Botが5%、ランダムBotが2%です。Bot戦の勝率は学習中の評価にも使います。どの相手の対局でも、4分の1（`--starter-share`）は生成カードの代わりに初期デッキで戦います（学習環境の設定 `starter` で環境ごとに指定します）。1回の更新には512並列×64手の対局を使い、4,096手ずつのミニバッチで3エポック学習します。学習率は学習時間（または `--total`）の進み具合に合わせて、最後に `--lr-end`（既定0.1）倍まで直線的に下げます。1回の更新の途中で方策の変化量（KL）が `--target-kl`（既定0.03）の1.5倍を超えたら、その回の残りのエポックを打ち切ります。

```powershell
.\tools\build-rl-env.ps1                 # build/frontage-rl.dll
cd rl
py -3.14 -m venv .venv
.venv\Scripts\python -m pip install numpy
.venv\Scripts\python -m pip install torch --index-url https://download.pytorch.org/whl/cu132
.venv\Scripts\python -m unittest discover -s tests
.venv\Scripts\python -m frontage_rl.bench
.venv\Scripts\python -m frontage_rl.train --run first --time-limit 90
.venv\Scripts\python -m frontage_rl.train --run duel --mode duel --time-limit 90
.venv\Scripts\python -m frontage_rl.evaluate runs\first\latest.pt --games 400
.venv\Scripts\python -m frontage_rl.evaluate runs\first\latest.pt --versus runs\first\update_00100.pt --sample
.venv\Scripts\python -m frontage_rl.evaluate runs\first\latest.pt --replay runs\replays --games 10 --starter-decks
.venv\Scripts\python -m frontage_rl.matchups runs\duel-v1\latest.pt --games 100
.venv\Scripts\python -m frontage_rl.ladder runs\duel-v1 runs\duel-v2 --every 250 --games 100
.venv\Scripts\python -m frontage_rl.release runs\duel-v2-cont\latest.pt --name duel
```

本番用のモデルは `rl/models/` に固定しています（`duel.pt` と `ctf.pt`）。`frontage_rl.release` は、チェックポイントから最適化の状態を除いて重みだけを保存し、出どころと観測の形を `manifest.json` に記録します。あわせて、別の実装で同じ出力になるかを確かめるための観測と出力の例を `<名前>.samples.json` に書き出します。入出力の形や使い方は `rl/models/README.md` にまとめています。

`frontage_rl.ladder` は、チェックポイント同士を総当たりで対戦させ、Eloレーティングを付けます。実行フォルダを渡すと、`--every` 回ごとのチェックポイントと `latest.pt` を使います。1組 `--games` 戦のうち、先手・後手と、生成カード・初期デッキ（`--decks both`）を半分ずつ入れ替えます。最初のチェックポイントを0とし、100点差がおよそ64%の期待勝率です。Botへの勝率と違って、学習が本当に強くなっているかを直接測れます。

`frontage_rl.matchups` は、12人のリーダーの初期デッキを総当たりで対戦させます。両陣営とも同じチェックポイントが操作し、1組 `--games` 戦のうち半分ずつ先手を入れ替えます。各リーダーの平均勝率と相性表を表示し、生の勝敗数を `runs/matchups/<実行名>-<モード>.json` に保存します。学習環境の設定 `leaders`（環境ごとの `[P1, P2]` のリーダー番号）で、対戦するリーダーを固定しています。

学習結果は `rl/runs/<名前>/` に保存されます。`latest.pt` と50更新ごとのチェックポイント、`log.jsonl`（損失、エントロピー、Bot戦の勝率、速度）が入ります。`--starter-decks` を付けると生成カードの代わりに初期デッキを使います。評価とリプレイは、チェックポイントを学習したモードで対戦します（`--mode` で変更できます）。リーダー戦の盤面には城も中央の壁もないので、観測では城の2チャンネルが0になり、全マスが有効になります。

`--replay フォルダ` は `--games` 局を `001.jsonl` から順に保存します。相手は `--opponent` の先頭（`greedy`・`random`・自分自身の `self`）か、`--versus` の先頭のチェックポイントです。形式は「リプレイ」節の `-record` と同じで、リーダー選択から決着まで両陣営の全操作と各局面が入ります。生成カードの対局もそのまま再生できます。`index.json` には各ファイルの陣営順の対局者名（`players`）、勝者（`winner`、0・1、引き分けと手数上限での打ち切りは2）、手数（`length`）が入ります。

```powershell
go run ./cmd/frontage -replay rl\runs\replays\001.jsonl
```

Botが先手で、学習側が1手も指さないうちに勝ったゲームは配り直します。CTFでは、召喚したユニットを転移カード2枚で敵城まで運べば初手番で勝てます。貪欲Botは0.16%のゲームでこの手順を見つけました。

#### 速度（RTX 4070、20スレッド）

| 測定 | 手/秒 |
| --- | --- |
| Go単体、1スレッド | 約1.2万 |
| DLL経由、256並列 | 約9.9万 |
| DLL経由＋方策推論（GPU、bf16）、256並列 | 約3.1万 |
| 同、1024並列 | 約4.8万 |
| 貪欲Botとの対戦、256並列 | 約0.9万（Bot側の1手読みが重い） |
| 学習全体（256並列、64手ずつ、3エポック） | 約0.8〜0.9万 |

DLLはGCの頻度を下げる設定（GOGC=400相当）にしています。全スレッドでGoだけを回す場合、この設定で約1.4倍速くなります。

#### 初回の学習結果

生成カードと既定の設定で90分学習しました（`ctf-v2`、2,643回の更新、4,330万手）。後手の初期手札を6枚にする前の、両者5枚のルールで学習したモデルです。評価では最も確率の高い手を選ばせ、各400戦しています。

| 相手 | 勝ち | 引き分け | 負け |
| --- | --- | --- | --- |
| 貪欲Bot | 96.8% | 0.0% | 3.3% |
| ランダムBot | 97.0% | 2.2% | 0.7% |
| 貪欲Bot（初期デッキ） | 98.3% | 0.0% | 1.8% |

貪欲Botへの勝率は、開始から約3分（100回の更新）で96%に達し、そこから先は伸びていません。Botとの対戦は、序盤以降の進み具合を測る指標になりません。そこで、最終モデルと途中のチェックポイントを毎手サンプリングで対戦させました（各400戦）。

| 相手 | 最終モデルの勝率 |
| --- | --- |
| 100回目の更新 | 61.8% |
| 500回目の更新 | 55.0% |
| 1000回目の更新 | 50.7% |
| 2000回目の更新 | 51.7% |

1000回目の更新（約1,600万手）より後は、はっきりした伸びはありません。学習したモデルは、転移カードも使って3〜4手番で敵城へ攻め込む速攻型です。後半は方策の更新幅（KL）が0.04〜0.06まで大きくなりました。この結果を受けて、KLが大きくなったら更新を打ち切る `--target-kl`（既定0.03）を入れました。

#### CTFの再学習の結果

後手6枚のルールで、学習を安定させる設定（後述の「学習」の項）に変えて、最初から90分学習し直しました（`ctf-v3`、1,526回の更新、5,000万手）。最後まで伸びていたため、最終モデルから学習率1e-4で始めて、さらに90分続けました（`ctf-v3-cont`、3,103回目の更新まで、1億168万手）。継続学習は1,568回目の更新で一度止まり、そこから再開しています。Botとの対戦の勝率は次のとおりです（いずれも後手6枚のルール、各400戦）。どのモデルも95%を超えていて、差は出ません。

| 相手 | `ctf-v2` | `ctf-v3` | `ctf-v3-cont` |
| --- | --- | --- | --- |
| 貪欲Bot | 96.8% | 96.5% | 98.0% |
| ランダムBot | 97.3% | 95.5% | 97.3% |
| 貪欲Bot（初期デッキ） | 97.8% | 98.3% | 98.8% |
| ランダムBot（初期デッキ） | 100.0% | 100.0% | 100.0% |

チェックポイント同士の総当たり（リーダー戦と同じ条件）のレーティングは次のとおりです。`ctf-v2` の最終モデルを0とします。

| チェックポイント | レーティング |
| --- | --- |
| `ctf-v2` 最終 | 0 |
| `ctf-v3` 1000回目の更新 | +105 |
| `ctf-v3` 最終 | +158 |
| `ctf-v3-cont` 1750回目の更新 | +134 |
| `ctf-v3-cont` 2000回目の更新 | +111 |
| `ctf-v3-cont` 2250回目の更新 | +150 |
| `ctf-v3-cont` 2500回目の更新 | +147 |
| `ctf-v3-cont` 2750回目の更新 | +171 |
| `ctf-v3-cont` 3000回目の更新 | +179 |
| `ctf-v3-cont` 最終 | +201 |

継続学習の前半は、学習率を上げ直した影響で `ctf-v3` の最終モデルを一度下回り、学習率が下がった後半で上回りました。`ctf-v3-cont` の最終モデルは、`ctf-v3` の最終モデルに59.5%、`ctf-v2` の最終モデルに81.5%の得点です。一方、2750回目・3000回目の更新との直接対戦は48.0%・50.0%で、最後の約350回の更新では伸びが見えないため、ここで止めました。

#### リーダー戦の学習結果

後手6枚のルールで、生成カードと既定の設定で90分学習しました（`duel-v1`、1,415回の更新、2,318万手）。約77%の更新で、最後のエポックの途中にKLによる打ち切りが入りました。評価の条件はCTFと同じです。

| 相手 | 勝ち | 引き分け | 負け |
| --- | --- | --- | --- |
| 貪欲Bot | 69.5% | 3.3% | 27.3% |
| ランダムBot | 94.3% | 5.0% | 0.7% |
| 貪欲Bot（初期デッキ） | 69.5% | 10.5% | 20.0% |
| ランダムBot（初期デッキ） | 100.0% | 0.0% | 0.0% |

リーダー戦の貪欲Botは敵リーダーへまっすぐ向かうため、CTFのBotより手強い相手です。途中のチェックポイントとの対戦（毎手サンプリング、各400戦）では、500回目の更新までは伸びていますが、その後は横ばいです。

| 相手 | 最終モデルの勝ち | 引き分け | 負け |
| --- | --- | --- | --- |
| 100回目の更新 | 57.8% | 11.5% | 30.7% |
| 500回目の更新 | 52.2% | 9.5% | 38.3% |
| 1000回目の更新 | 43.5% | 11.5% | 45.0% |

その後、学習を安定させる設定（後述の「学習」の項）に変えて、最初から90分学習し直しました（`duel-v2`、1,239回の更新、4,060万手）。最後まで伸びていたため、最終モデルから学習率1e-4で始めて、さらに90分続けました（`duel-v2-cont`、2,612回目の更新まで、8,559万手）。Botとの対戦の勝率は次のとおりです。

| 相手 | `duel-v1` | `duel-v2` | `duel-v2-cont` |
| --- | --- | --- | --- |
| 貪欲Bot | 69.5% | 75.2% | 82.0% |
| ランダムBot | 94.3% | 95.0% | 93.2% |
| 貪欲Bot（初期デッキ） | 69.5% | 83.5% | 85.8% |
| ランダムBot（初期デッキ） | 100.0% | 99.5% | 100.0% |

チェックポイント同士の総当たり（`ladder`、各組100戦、生成カードと初期デッキが半々、最も確率の高い手）のレーティングは次のとおりです。`duel-v1` の250回目の更新を0とし、100点差がおよそ64%の期待勝率です。継続学習は1,750回目の更新以降ほぼ横ばいで、その後の差は誤差（±25点程度）の範囲です。

| チェックポイント | レーティング |
| --- | --- |
| `duel-v1` 250回目の更新 | 0 |
| `duel-v1` 1000回目の更新 | +68 |
| `duel-v2` 500回目の更新 | +118 |
| `duel-v2` 1000回目の更新 | +163 |
| `duel-v2` 最終 | +191 |
| `duel-v2-cont` 1500回目の更新 | +188 |
| `duel-v2-cont` 1750回目の更新 | +215 |
| `duel-v2-cont` 2000回目の更新 | +222 |
| `duel-v2-cont` 2500回目の更新 | +234 |
| `duel-v2-cont` 最終 | +233 |

`duel-v2-cont` の最終モデルは、`duel-v2` の最終モデルに60.0%、`duel-v1` の1000回目の更新に67.0%の得点です（引き分けは半分の勝ちとして数えます）。

`duel-v1` とCTFの `ctf-v2` の最終モデル同士の自己対戦（最も確率の高い手、各1,000戦）での先手・後手の勝率は次のとおりです。`ctf-v2` は旧ルールで学習したモデルで、後手6枚のルールで対戦させています。

| モード | デッキ | P1（先手） | P2（後手） | 引き分け |
| --- | --- | --- | --- | --- |
| リーダー戦 | 生成カード | 49.7% | 44.9% | 5.5% |
| リーダー戦 | 初期デッキ | 44.3% | 43.0% | 12.8% |
| CTF | 生成カード | 50.0% | 49.0% | 1.0% |
| CTF | 初期デッキ | 50.5% | 48.0% | 1.5% |

Windows x64でCLIと本編C APIをビルドするには、Go・Zig・Visual StudioのC++ツールを用意して実行します。

```powershell
.\tools\build-windows-game.ps1
.\build\frontage.exe -mode story -seed 42
```

生成される `build/frontage-game.h` をインクルードし、`build/frontage-game.lib` をリンクします。実行時は `build/frontage-game.dll` をクライアントの実行ファイルと同じ場所に置きます。

| C API | 使い方 |
| --- | --- |
| `FrontageGameAPIVersion()` | コマンドとJSONの契約のバージョンを返します。リーダー選択に対応する版は2です。 |
| `FrontageCreateGame(mode, seed)` | `story`、`duel`、`siege`、`ctf` のいずれかと64ビットのシードを指定します。失敗時は0です。 |
| `FrontageGetGameState(handle)` | 状態をUTF-8のJSON文字列で取得します。 |
| `FrontageApplyGameCommand(handle, command)` | CLIと同じ操作文字列を送り、結果と操作後の状態を取得します。 |
| `FrontageStartGameReplay(handle)` | 現在の状態から記録を開始します。成功時は0、失敗時は-1です。 |
| `FrontageGetGameReplay(handle)` | CLIで開けるUTF-8のJSON Linesを取得します。成功時は `FrontageFreeString` で解放します。記録が取得できない場合はNULLです。 |
| `FrontageFreeString(response)` | 状態・操作結果・リプレイの取得関数が返した文字列を解放します。 |
| `FrontageCloseGame(handle)` | セッションを破棄します。成功時は0、無効なハンドルは-1です。 |
| `FrontageLoadPolicy(path)` | 学習済みモデル（`rl/models/duel.safetensors` など）を読み込み、モデルハンドルを返します。失敗時は0です。 |
| `FrontageSuggestCommand(handle, policy)` | リーダー選択または戦闘で、判断を待っている側の次の一手を `{"ok":true,"command":"...","value":0.3}` のJSONで返します。リーダーはCLIの `-ai` と同じくシードから無作為に選び、1手番に64回操作しても終えない場合は `end` を返します。ゲームは変わらないので、`command` を `FrontageApplyGameCommand` で送ります。詳しくは `rl/models/README.md` を参照してください。 |
| `FrontageFreePolicy(policy)` | モデルハンドルを解放します。成功時は0、無効なハンドルは-1です。 |
| `FrontageSetGameViewer(handle, side)` | 以降の状態で、指定した陣営（0か1）の手札だけを返します。AIと対戦するときに相手の手札を隠すために使います。-1で手番側の手札に戻します。成功時は0、無効なハンドルや陣営は-1です。リプレイには両者の手札が残ります。 |

応答の `ok` を確認し、`state.legal` の操作文字列をそのまま送れます。不正操作では `ok=false` と `error` が返り、状態は保持されます。無効なハンドルの `state` は `null` です。勝者の番号は `state.battle.winner` の0または1で、進行中は-1、引き分けは2です。CTFの `hand` は現在の手番側の手札です。

開戦前は `state.phase` が `leader_select`、`state.battle` が `null` です。`state.select_side` に選択する陣営番号、`state.leader_choices` に候補と固有スキル、`state.leaders` に各陣営の選択結果が入ります。対象を取る発動スキルの形式は `skill 発動元 スキルID 対象` です。

駒・カード・リーダーの `skill_details` には、発動タイミング、対象、射程、効果、効果量、条件、資材コストが入ります。`timing` が `active` のスキルはコマンドで発動し、それ以外は指定されたイベントで適用されます。射程は縦横の距離で、`max_range` が `-1` の効果には固有の射程上限がありません。駒の `max_hp` と `base_attack` は盤面上の駒が持つ基準値、`hp` と `attack` は現在値です。

複数効果カードの `kind` は `composite` です。`effects` に解決順で `effect`・`target`・`amount` が並びます。カード使用時にコストを一度支払い、各効果を汎用Actionの子イベントとして解決します。通常の対象指定は `play 番号 対象`、転移を含むカードやCTFでは `play 番号 発動元 対象` を使います。ドローは山札の残りと手札上限まで行います。

資材の残高は `state.battle.players[].materials`、リーダーの資材は `primary_material`、配置済みの土地の産出種別は `state.battle.cells[].land.material` に入ります。既存の `supply` はAETHERの残高です。各カードの `cost` は支払額の合計、`material_cost` は資材別の支払額、`required_lands` は所有が必要な土地の種別、`produces` は土地カードの産出種別です。`leader_choices[].starter_cards` で各デッキのユニットと魔法を確認できます。ドローカードには座標が不要で、`play 番号` だけで使います。

ビルド後、Visual Studioのx64開発者用PowerShellで `.\tools\test-windows-game.ps1` を実行すると、ストーリー全3戦とCTFで各操作後の状態と記録ファイルを比較し、DLLで記録した対局をCLIで再生します。

## 実行

開発用のTCPサーバーを起動します。

```sh
go run ./cmd/server -addr 127.0.0.1:8275
```

### オンライン対戦

サーバー起動後、別々の端末で同じ対戦モードを指定して接続します。Windows PowerShellでは次のようにデッキファイルを作り、そのまま対戦に使えます。

```powershell
go run ./cmd/frontage -starter-deck 1 | Set-Content -Encoding UTF8 deck.json
go run ./cmd/frontage -connect 127.0.0.1:8275 -mode duel -deck deck.json
```

| モード | 勝利条件 |
| --- | --- |
| `duel` | 7×7の盤面で相手のリーダーを撃破すると勝利します。40手番で引き分けです。 |
| `siege` | P1が5×5盤面の中央の城をユニットで占有し、手番を終えると勝利します。P2は40手番守り切ると勝利します。 |
| `ctf` | 左右に分かれた戦線で、相手の城をユニットで占有して手番を終えると勝利します。40手番で引き分けです。 |

デッキJSONはカードキーを並べた配列です。実装済みカードから8～40枚を選び、接続時に送ります。ストーリーで作ったデッキを使う場合は、`-record story.jsonl` で保存したリプレイを `-deck story.jsonl` に指定すると、最終記録時点のデッキが送られます。サーバーは試合の処理に必要なデッキをメモリに持ち、デッキを永続保存しません。

先にマッチ要求を受け付けたプレイヤーがP1です。開始後は `leader 番号` でリーダーを選び、`legal` で自分の合法手を確認できます。対戦中に切断すると、接続中の相手が勝利します。サーバーを証明書付きで起動した場合は、クライアントにも `-tls` を指定してください。

クライアント実装では既存のTCPフレームを使います。6バイトのリトルエンディアンのヘッダーに2バイトのタグと4バイトの本文サイズを入れ、UTF-8のJSON本文を続けます。

| タグ | 本文 |
| --- | --- |
| `0x4000` | マッチ要求。`Type` は0で、`Mode` と `Deck` にルール名とカードキーの配列を入れます。 |
| `0x4001` / `0x4002` | 成立時は `MatchID`、拒否時は `error` を返します。 |
| `0x800C` | 操作要求。`match_id`、受信した状態の `revision`、`command` を送ります。 |
| `0x800D` | 個別の対戦状態。`side` と `state` を返し、拒否時は `error`、決着時は `winner` と `reason` を含みます。 |

TLSを使う場合は証明書と秘密鍵を両方指定します。

```sh
go run ./cmd/server -addr :8275 -tls-cert cert.pem -tls-key key.pem
```

PvEは現在、メイン／サブデッキのドローとパスによるターン進行に対応しています。NPCはドローしてパスします。カード使用・スキル・複合ドローは実装途中です。クライアントはサーバーからの `SyncPacket` に同じ `sync_cause` を返してください。

## Windowsでのビルド

以下はリポジトリ直下のPowerShellで実行します。Windows/amd64、Go 1.27.0、Zig 0.16.0、Visual Studio 2026のMSVCで確認しています。

### サーバーのみ

サーバーにはCコンパイラは不要です。

```powershell
New-Item -ItemType Directory -Path build -Force | Out-Null
$env:CGO_ENABLED = '0'
go build -o ./build/frontage-server.exe ./cmd/server
.\build\frontage-server.exe -addr 127.0.0.1:8275
```

### C/C++向け通信クライアントDLL

`lib/client/io` はcgoを使うため、Cコンパイラが必要です。MSVCの `cl.exe` をcgo用の `CC` に指定すると、Goが渡すGCC形式のオプションを受け付けず失敗します（[Go側のMSVC対応状況](https://github.com/golang/go/issues/20982)）。ここではZig内蔵Clangを使います。

GoとZigをPATHから呼び出せることを確認し、cgoとコンパイラを明示します。

```powershell
go version
zig version
New-Item -ItemType Directory -Path build -Force | Out-Null
$env:CGO_ENABLED = '1'
$env:CC = 'zig cc -target x86_64-windows-gnu'
$env:CXX = 'zig c++ -target x86_64-windows-gnu'
go build ./...
go build -buildmode=c-shared -o ./build/frontage-client.dll ./lib/client/io
go test ./...
```

`build/frontage-client.dll` と、C/C++からインクルードする `build/frontage-client.h` が生成されます。通常テストはC連携部分も含めて成功しています。

ローカルPvEのサンプル専用DLLは別のビルド対象で、[samplegame/](samplegame/README.md) にまとめています。

CコンパイラがPATHにないと、Goは通常cgoを無効にします。その状態では `go build ./...` が成功してもDLL用のソースは対象外で、`go test ./...` は `clientMu` などの未定義エラーになります。`go env CGO_ENABLED CC` と `Get-Command zig,gcc,clang -ErrorAction SilentlyContinue` で設定と実行ファイルの場所を確認してください。IDEにコンパイラが同梱されていても、通常のPowerShellのPATHには登録されていない場合があります。

Go/Zigのビルドキャッシュへの書き込みで `AccessDenied` が出る場合は、ビルド前に保存先をプロジェクト内へ変更できます。`.gocache/` はGitの対象外です。依存パッケージの保存先（`go env GOMODCACHE`）への書き込み権限と、初回ダウンロード時のネットワークアクセスは別途必要です。

```powershell
$env:GOCACHE = Join-Path (Get-Location) '.gocache'
$env:ZIG_GLOBAL_CACHE_DIR = Join-Path $env:GOCACHE 'zig-global'
$env:ZIG_LOCAL_CACHE_DIR = Join-Path $env:GOCACHE 'zig-local'
```

確認環境では `go test -race ./...` に `WaitOnAddress` / `WakeByAddress*` のリンクエラーが出ました。`$env:CGO_LDFLAGS = '-lapi-ms-win-core-synch-l1-2-0'` の設定後、`go test -race ./pkg` ではリンクを通過しましたが、ThreadSanitizerのメモリ確保エラーで実行に失敗しています。この環境での `-race` 成功は未確認です。通常のビルド・テストにはこの追加フラグは不要です。

### MSVCからDLLを利用する

DLLはZigで生成し、利用するC/C++プログラムはMSVCでビルドできます。Visual Studioのx64開発者用PowerShellで、インポートライブラリを生成します。

```powershell
@'
LIBRARY frontage-client.dll
EXPORTS
    InitClient
    CloseClient
    SendWaitMatchMake
    FreeCardView
    FreeBoardView
'@ | Set-Content -LiteralPath ./build/frontage-client.def -Encoding ascii
lib /nologo /machine:x64 /def:build/frontage-client.def /out:build/frontage-client.lib
```

MSVC側では `frontage-client.h` をインクルードし、`frontage-client.lib` をリンクします。実行時は `frontage-client.dll` を実行ファイルと同じディレクトリに置きます。この構成でMSVCのC・C++両方のリンク・実行を確認済みです。公開関数を追加・変更した場合は、上記の `.def` の一覧も更新してください。

## 検証

```sh
go test -race ./...
```

盤面・イベントの試行実行が元の状態を変更しないこと、TCP／TLSでの接続・6ターン進行・切断・再接続、同期タイムアウトを確認します。

`Board.Copy()` と `Sandbox()` はプレイヤー・カード・駒の可変データをコピーします。StructureとSkillの定義は共有するため、不変として扱います。過去の盤面を保持する場合はCHAIN方式または `Copy()` を使ってください。SWAP方式は2世代の盤面を再利用します。内部で別のActionStateを保持する状態型は `ActionStateCloner` を実装し、試行実行時の参照関係を保ちます。

## License

frontage © 2025 ahaha-craft.org  
Licensed under the MIT License with the Commons Clause restriction.  
Commercial use or resale is prohibited.

## サンプルゲーム

サンプル専用のCLI・ルール・C API・ビルドスクリプトは `samplegame/` にまとめています。リポジトリ直下から次のコマンドで起動できます。

```sh
go run ./samplegame/cmd/sample-game -seed 1
```

Windowsのサンプル用DLL・LIB・EXEは次のコマンドで `samplegame/build/` に生成します。

```powershell
.\samplegame\tools\build-windows-client.ps1
```

ローカルPvEの生成・状態取得・操作・キャンセル・解放APIの契約は [SAMPLE_GAME_C_API.md](samplegame/lib/client/io/SAMPLE_GAME_C_API.md) を参照してください。

サンプルは25種類のカードに対応しています。毒・シールド・送還・生贄・全体凍結・召喚時の回復やドローに加え、建築家の「建設」スキルで自身を防壁（Structure）へ変えられます。カード一覧と操作方法は [サンプルゲームの説明](samplegame/README.md) にあります。
