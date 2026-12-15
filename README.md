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

リーダーごとに専用の初期デッキ14枚を使います。コアの下の土地と開始時の資材も、選んだリーダーの資材になります。各デッキには複数効果のカードが1枚入ります。たとえば「潮の帰港」は味方ユニットを転移させてからそのHPを3回復し、「七彩の跳躍」は転移、攻撃力＋1、ドロー1枚の順に処理します。

土地は自分の手番の開始時に、カードに記載された種類の資材を産出します。ストーリーの報酬や商人で他の資材の土地や「焔樹の番人」などの複数種類の土地を要求するカードを追加できます。プリマは資材の支払いに代用でき、召喚や発動に必要な土地は自分で所有する必要があります。

Windows x64でCLIと本編C APIをビルドするには、Go・Zig・Visual StudioのC++ツールを用意して実行します。

```powershell
.\tools\build-windows-game.ps1
.\build\frontage.exe -mode story -seed 42
```

生成される `build/frontage-game.h` をインクルードし、`build/frontage-game.lib` をリンクします。実行時は `build/frontage-game.dll` をクライアントの実行ファイルと同じ場所に置きます。

| C API | 使い方 |
| --- | --- |
| `FrontageGameAPIVersion()` | コマンドとJSONの契約のバージョンを返します。リーダー選択に対応する版は2です。 |
| `FrontageCreateGame(mode, seed)` | `story` または `ctf` と64ビットのシードを指定します。失敗時は0です。 |
| `FrontageGetGameState(handle)` | 状態をUTF-8のJSON文字列で取得します。 |
| `FrontageApplyGameCommand(handle, command)` | CLIと同じ操作文字列を送り、結果と操作後の状態を取得します。 |
| `FrontageFreeString(response)` | 上の2関数が返した文字列を解放します。 |
| `FrontageCloseGame(handle)` | セッションを破棄します。成功時は0、無効なハンドルは-1です。 |

応答の `ok` を確認し、`state.legal` の操作文字列をそのまま送れます。不正操作では `ok=false` と `error` が返り、状態は保持されます。無効なハンドルの `state` は `null` です。勝者の番号は `state.battle.winner` の0または1で、進行中は-1、引き分けは2です。CTFの `hand` は現在の手番側の手札です。

開戦前は `state.phase` が `leader_select`、`state.battle` が `null` です。`state.select_side` に選択する陣営番号、`state.leader_choices` に候補と固有スキル、`state.leaders` に各陣営の選択結果が入ります。対象を取る発動スキルの形式は `skill 発動元 スキルID 対象` です。

駒・カード・リーダーの `skill_details` には、発動タイミング、対象、射程、効果、効果量、条件、資材コストが入ります。`timing` が `active` のスキルはコマンドで発動し、それ以外は指定されたイベントで適用されます。射程は縦横の距離で、`max_range` が `-1` の効果には固有の射程上限がありません。駒の `max_hp` と `base_attack` は盤面上の駒が持つ基準値、`hp` と `attack` は現在値です。

複数効果カードの `kind` は `composite` です。`effects` に解決順で `effect`・`target`・`amount` が並びます。カード使用時にコストを一度支払い、各効果を汎用Actionの子イベントとして解決します。通常の対象指定は `play 番号 対象`、転移を含むカードやCTFでは `play 番号 発動元 対象` を使います。ドローは山札の残りと手札上限まで行います。

資材の残高は `state.battle.players[].materials`、リーダーの資材は `primary_material`、配置済みの土地の産出種別は `state.battle.cells[].land.material` に入ります。既存の `supply` はAETHERの残高です。各カードの `cost` は支払額の合計、`material_cost` は資材別の支払額、`required_lands` は所有が必要な土地の種別、`produces` は土地カードの産出種別です。`leader_choices[].starter_cards` で各デッキのユニットと魔法を確認できます。ドローカードには座標が不要で、`play 番号` だけで使います。

ビルド後、Visual Studioのx64開発者用PowerShellで `.\tools\test-windows-game.ps1` を実行すると、ストーリー全3戦とCTFをCLIとMSVC経由のDLLで再生し、各操作後のJSONを比較します。

## 実行

開発用のTCPサーバーを起動します。

```sh
go run ./cmd/server -addr 127.0.0.1:8275
```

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
