# サンプルゲームのC API

ローカルPvE専用のC APIを `samplegame/lib/client/io` にまとめています。生成されるヘッダーは `samplegame/build/frontage-client.h`、MSVCのインポートライブラリは `samplegame/build/frontage-client.lib`、実行時ライブラリは `samplegame/build/frontage-client.dll` です。通常の接続・マッチング用APIはリポジトリ直下の `lib/client/io` にあり、別のDLLとしてビルドします。

サンプルクライアントには `samplegame/build/` 内のDLL・ヘッダー・LIBを同じ組として使用してください。リポジトリ直下の `build/` にある同名ファイルは通信用です。

## Windowsビルド

Go、Zig、Visual Studioのx64 C++ツールを用意し、バックエンドのリポジトリで実行します。

```powershell
.\samplegame\tools\build-windows-client.ps1
```

DLLとヘッダーをGoで生成した後、ヘッダーのexport一覧からMSVC用LIBを生成します。サンプルCLIも同じソースで `samplegame/build/sample-game.exe` に生成します。Go/Zigの共有キャッシュは既定でリポジトリ直下の `.gocache` に置きます。サンプル用DLLのC API関数名とDLL名は維持しています。

```powershell
$env:CGO_ENABLED = '1'
$env:CC = 'zig cc -target x86_64-windows-gnu'
$env:CXX = 'zig c++ -target x86_64-windows-gnu'
go test ./samplegame/...
.\samplegame\build\sample-game.exe -auto -quiet -seed 1
```

## 公開関数

| 関数 | 契約 |
| --- | --- |
| `SampleGameAPIVersion()` | 現在のJSONスキーマ番号1を返す |
| `CreateSampleGame(int64_t seed)` | 新しい対戦の非ゼロの `uint64_t` ハンドルを返す。失敗時は0 |
| `GetSampleGameState(handle)` | 現在の状態をUTF-8のJSON文字列で返す |
| `ApplySampleGameCommand(handle, command)` | 操作し、NPC応答も進めて結果JSONを返す |
| `CancelSampleGame(handle)` | 操作の区切りでの中断を要求。手番単位の一括ロールバックではない |
| `CloseSampleGame(handle)` | 中断を要求し、実行中のアクセスを待って破棄する。成功0、不正ハンドル-1 |
| `FreeSampleGameString(char*)` | このAPIが返した文字列を解放。nullは許容 |

JSON文字列はコピーしてから、必ず同じDLLの `FreeSampleGameString` で解放してください。`free`や`delete`は使いません。GoポインターはC/C++へ公開せず、ハンドルはプロセス内で再利用しません。異なる対戦は独立しており、同一対戦の読み取りと操作は直列化されます。close後のハンドルから状態は取得できません。

## 操作と状態

コマンドはサンプルCLIの `play 1 B4`、`move B4 B3`、`attack B2 C2`、`skill B4 build`、`end` に対応します。`step`でAIのおすすめの1手、`auto`で双方の自動対戦を実行できます。

応答は `version`、`engine`、`id`、`ok`、`error`、`events`、`state` を持ちます。`engine`は `frontage/sample-game` です。対戦の初回応答IDは0、Applyを呼ぶたびに不正操作も含めて1増加します。

`state`には盤面サイズ、手番・陣営・勝敗、両プレイヤーのHP・マナ・手札枚数・山札枚数、駒、手札、合法なコマンド候補、ヒント、戦闘統計を含みます。合法手は `samplegame/internal/samplegame` の `Game.LegalCommands()` が既存の判定を使って生成します。召喚・魔法・攻撃などのルールをクライアントへ複製する必要はありません。

`state.catalogue` は全25種類のカード定義です。手札と同じ `key`、`name`、`description`、`effect`、`cost`、`targets`、`hp`、`atk`、`range`、`icon` に加え、`move_range`（通常1・斥候2・魔法0）、`on_summon`（`heal` / `draw` / 空文字）、`summon_value`、`skills` を返します。手札にはインスタンスの `id` が付き、`cost` は現在の使用コストです。

駒には `shield`（残りのダメージ軽減量）、`poison_turns`（所有者の手番開始時に毒ダメージを受ける残り回数）、`move_range` も含みます。シールドと毒がない場合は0で、移動距離は通常1・斥候2・コア0です。既存の `frozen` と併せて表示できます。追加フィールドはJSONスキーマ番号1の互換拡張で、C関数のシグネチャは変更していません。新カードの対象指定にも `state.legal` を使えます。

### StructureとSkill

初期手札の6枚目は建築家（`architect`）です。カードと駒の `skills` は、スキルの `key`、`name`、`description`、`cost`、追加対象数 `targets`、建設するStructureのキー `structure` を持ちます。スキルがない場合は空配列です。駒のスキルには、所有者・マナ・行動回数・凍結を考慮した `available` も付きます。

建築家のスキルは `key="build"`、マナ1、追加対象0、`structure="barricade"` です。`ApplySampleGameCommand(handle, "skill B4 build")` によりB4の建築家が消滅し、同じマスに所有者が同じ防壁（HP6）が現れます。召喚直後は発動できませんが、`play 6 B4` → `play 4 B4`（疾風）→ `skill B4 build` の順なら初期手札だけで確認できます。

合法手の例は `{"command":"skill B4 build","kind":"skill","card":0,"source":16,"skill":"build","targets":[]}` です。`source` は行優先のマス番号（`y * width + x`）で、`targets` は発動元を含まない追加対象だけです。クライアントは `state.legal` の `command` をそのまま送信できます。

`state.structures` は駒とは別の配列で、`id`、`key`、`name`、`description`、`icon`、`x`、`y`、`side`、`hp`、`max_hp`、`shield` を持ちます。建設後の建築家は `state.pieces` から消えます。`state.structure_catalogue` はStructureの定義一覧（現在は防壁1種）です。建物がない場合も配列を返します。

防壁への攻撃やダメージ魔法は通常のコマンドで指定でき、移動・召喚・転移先には使えません。建築家の消滅は撃破数 `deaths` を増やしません。統計に `skills`、`structures_built`、`structures_destroyed` を追加しています。

不正操作は `ok=false` とエラー理由を返し、ゲーム状態を変更しません。不正ハンドルでは `state=null` です。C++側は `ok` を確認してから状態を利用してください。

`samplegame/internal/samplegame` はPR #22のサンプルゲームを基に、毒・シールド・送還・生贄・全体凍結・召喚時効果・建設スキルとStructureを加えたものです。通常サーバーのTCP PvEとは独立しており、サンプルの5×5・25種カードのルールで対戦します。[カード一覧とルール](../../../README.md)を参照してください。
