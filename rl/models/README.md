# 本番用モデル

強化学習で作った、対戦AIの本番用モデルです。`rl/runs/` の学習記録とは別に固定して置いています。学習や実験で上書きされることはありません。各ファイルの出どころ・ハッシュ・観測の形は `manifest.json` に記録しています。

| ファイル | モード | 元のチェックポイント | 学習量 |
| --- | --- | --- | --- |
| `duel.pt`・`duel.safetensors` | リーダー戦（`duel`） | `rl/runs/duel-v2-cont/latest.pt` | 2,612回の更新、8,559万手 |
| `ctf.pt`・`ctf.safetensors` | CTF（`ctf`） | `rl/runs/ctf-v3-cont/latest.pt` | 3,103回の更新、1億168万手 |

`.pt` はPython（PyTorch）用、`.safetensors` は同じ重みのGo用です。

モードごとに別のモデルです。リーダー戦のモデルをCTFに使ったり、その逆をしたりはできません。

## 強さ

どちらも後手の初期手札が6枚のルールで、最も確率の高い手を選ばせて測りました（各400戦）。

| 相手 | `duel.pt` | `ctf.pt` |
| --- | --- | --- |
| 貪欲Bot（生成カード） | 82.0% | 98.0% |
| 貪欲Bot（初期デッキ） | 85.8% | 98.8% |
| ランダムBot（生成カード） | 93.2% | 97.3% |
| ランダムBot（初期デッキ） | 100.0% | 100.0% |

前の版との直接対戦（各100戦、引き分けは半分の勝ち）では、`duel.pt` が `duel-v2` の最終モデルに60.0%、`ctf.pt` が `ctf-v2` の最終モデルに81.5%の得点です。

## 学習の条件

- 盤面はCTFが通常のCTF盤面、リーダー戦が壁のない7×7です。手番の上限は40手番（各20手番）で、超えると引き分けです。
- 生成カードの対局が4分の3、初期デッキの対局が4分の1です。カードは種類の名前ではなく、コスト・攻撃力・効果などの数値で見ているので、新しいカードにもそのまま使えます。
- リーダーの選択はモデルではなく、学習時は無作為に選んでいます。モデルが手を選ぶのは開戦後（`state.battle` がある状態）だけです。

## 使い方

### ゲームDLLから使う

本番のゲームDLL（`lib/game`、`frontage-game.dll`）に、モデルで次の一手を選ぶ関数があります。推論は純粋なGo（`internal/policy`）で、PythonやGPUは要りません。CPUで1手あたり約7ミリ秒です。

| C API | 使い方 |
| --- | --- |
| `FrontageLoadPolicy(path)` | `rl/models/duel.safetensors` などを読み込み、モデルハンドルを返します。失敗時は0です。観測の形が今のゲームと違うモデルも0になります。1つのハンドルを複数のゲームで同時に使えます。 |
| `FrontageSuggestCommand(game, policy)` | 手番側の次の一手をJSONで返します（`{"ok":true,"command":"move C2 C3","value":0.3}`）。ゲームは変わりません。`command` を `FrontageApplyGameCommand` にそのまま送ります。モードが違うモデルや、開戦前・終局後は `ok=false` と `error` です。文字列は `FrontageFreeString` で解放します。 |
| `FrontageFreePolicy(policy)` | モデルハンドルを解放します。成功時は0、無効なハンドルは-1です。 |

AIの手番（`state.battle` があり、手番の陣営がAI）のたびに `FrontageSuggestCommand` を呼び、返った手を適用します。リーダーの選択は対象外なので、AI側のリーダーは別に選んでください。`value` は手番側から見た勝ちやすさの目安です。学習時の補正を含まないので、同じ対局の中での比較にだけ使えます。

Goから直接使う場合は `internal/policy` を使います。

```go
net, err := policy.Load("rl/models/duel.safetensors") // net.Mode == "duel"
command, err := net.Choose(game)                       // 最も点の高い合法手
err = game.Apply(command)
```

`net.Decide(game)` は、点数を付けた合法手の一覧・各手の点数（logits）・価値も返します。

### 手の選び方

`internal/policy` は次の手順で1手を選んでいます。別の言語で実装し直すときも同じ手順です。

AIの手番（`Game.ActiveSide()` がAIの陣営）になるたびに、次の手順で1手ずつ選びます。

1. `legal := game.LegalCommands()` で合法手を取ります。256手を超えたら、先頭の255手と最後の手番終了（`end`）だけを残します。手番終了は常に最後の手です。
2. 観測を作ります。どちらも `internal/maingame/observe.go` にあり、手番側から見た情報だけを書き出します。
   - `game.Observe(legal, board, global, hand)` で盤面・全体・手札を書きます。
   - 合法手ごとに `game.EncodeCommand(legal[k], actions[k*5:(k+1)*5])` を呼びます。
3. ネットワークに入れて、合法手ごとのスコア（logits）を受け取ります。
4. スコアが最大の手 `legal[argmax]` を `game.Apply` で適用します。評価の数値はこの選び方（貪欲）で測っています。確率に従って選ぶと手が散らばり、やや弱くなります。

### 入力と出力

| 入力 | 形 | 型 | 内容 |
| --- | --- | --- | --- |
| `board` | (70, 7, 7) | float32 | 盤面。チャンネル、行、列の順（`Observe` の `board` そのもの） |
| `global` | (270,) | float32 | 手番数・リーダーの体力・手札と山札の枚数・資材と収入・リーダーのスキル・残り山札の平均など、盤面以外の情報 |
| `hand` | (8, 129) | float32 | 手札8枠。各枠の先頭が1ならカードがあります |
| `actions` | (合法手の数, 5) | int32 | 各合法手の種類・手札の枠・元のマス・対象のマス・スキルの枠。該当がない欄は-1です |
| `counts` | () | int32 | 合法手の数 |

出力は、合法手ごとのスコア（合法手の数の長さ）と、手番側から見た勝ちやすさ（おおよそ-1〜1、手の選択には不要）です。バッチで動かすときは `actions` を-1で埋め、`counts` より後ろのスコアは無視します。

### 読み込み

Pythonでは、学習コードの `load_policy` でそのまま読み込めます。

```python
from frontage_rl.evaluate import load_policy
net = load_policy("models/duel.pt", torch.device("cpu"))  # net.mode == "duel"
logits, value = net(board, global_, hand, actions, counts)  # 先頭にバッチの次元を付けます
```

`.pt` はPyTorchの保存形式で、`model`（重み、float32）、`args`（`mode`・`width`=128・`blocks`=4・学習時の補正の係数）、`layout`（観測の大きさ）が入っています。ネットワークの構造は `rl/frontage_rl/model.py` の `PolicyNet` です（約158万パラメータ）。

`.safetensors` は同じ重みを、ライブラリなしで読める形式（8バイトのヘッダー長、JSONのヘッダー、float32の生データ）で保存したものです。ヘッダーの `__metadata__` に、モード・幅・ブロック数・観測の大きさが入っています。`internal/policy` はこれを読み、`model.py` と同じ計算をGoで行います。

### 実装の確認

`duel.samples.json` と `ctf.samples.json` には、モデルと貪欲Botの1局から7手ごとに取った観測4件と、そのときのネットワークの出力が入っています。`internal/policy` のテスト（`go test ./internal/policy`）は、この観測をGoのネットワークに入れ、PyTorchと同じ点数になること（差は1e-5程度）と、選ぶ手が同じことを確かめています。対局の設定（`config`、学習環境の設定と同じ形）とモデルが選んだ手の番号（`choices`）も入っているので、同じ対局を再現できます。

```json
{"mode": "duel", "layout": {...}, "config": {"envs": 1, "seed": 777, ...}, "choices": [3, 0, ...], "samples": [
  {"step": 0, "legal": ["move ...", ..., "end"], "board": [...], "global": [...], "hand": [...],
   "actions": [[...], ...], "logits": [...], "value": 0.12}
]}
```

`legal` は合法手の操作文字列で、`actions` と `logits` の行と同じ順です。float32の計算なので、`logits` と `value` は1e-4程度の誤差で一致すれば十分です。保存したモデルをPythonで読み直した場合の差は4e-6でした。

## 注意

- **観測の作り方はテストで固定しています。** モデルは `observe.go` が書き出す数値の並びをそのまま学習していて、チャンネルの順番や数え方、カードの特徴量が変わると、エラーにはならずに弱くなります。そこで `internal/rlenv/release_test.go` が、`samples.json` の対局を再現し、合法手・盤面・全体・手札・手の符号化が保存時と1ビットも違わないことを確かめます（`go test ./internal/rlenv`）。`observe.go` の書き方を整理するだけなら、このテストは通ります。
- **このテストが失敗したら、** 観測の変更を元に戻すか、新しい観測で学習し直してからモデルを入れ替えます（入れ替えると `samples.json` も書き直されます）。ルールや貪欲Botの変更で対局の進み方が変わった場合も失敗します。そのときは観測の作り方は同じでも、モデルが学習した前提からずれていないかを確かめてください。`manifest.json` の `observe_go_sha256` は、保存したときの `observe.go` のハッシュで、何が変わったかを調べる手がかりです。
- **ルールの変更にも注意してください。** 後手の手札枚数、手番の上限、勝利条件、カードの効果の数値などを大きく変えると、学習した前提から外れて弱くなることがあります。
- モデルの入れ替えは、`rl/` で次のコマンドを実行します。`models/` のファイルと `manifest.json` が更新されます。

```powershell
.venv\Scripts\python -m frontage_rl.release runs\duel-v2-cont\latest.pt --name duel
```
