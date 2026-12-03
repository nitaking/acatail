# azlogtail — Azure のターミナル向けログビューアー

[English](README.md) · 日本語

[![Release](https://img.shields.io/github/v/release/nitaking/azlogtail?sort=semver)](https://github.com/nitaking/azlogtail/releases/latest)
[![CI](https://github.com/nitaking/azlogtail/actions/workflows/ci.yml/badge.svg)](https://github.com/nitaking/azlogtail/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/nitaking/acatail.svg)](https://pkg.go.dev/github.com/nitaking/acatail)
[![Go version](https://img.shields.io/github/go-mod/go-version/nitaking/azlogtail)](go.mod)
[![Downloads](https://img.shields.io/github/downloads/nitaking/azlogtail/total)](https://github.com/nitaking/azlogtail/releases)

`azlogtail` は、Azure Container Apps、Container Apps Jobs、App Service の Web アプリのログをターミナルで読むツールです。稼働中のアプリのログを追ったり、終了した Job のログを実行履歴から開いたりできます。履歴からログを開くときは、Log Analytics のクエリを書く必要はありません。

以前の名前は `acatail` です。インストール済みの方は [acatail からの移行](#acatail-からの移行) を参照してください。

![azlogtail --demo の操作：Container App のライブログ、ジョブの実行履歴の失敗だけへの絞り込み、失敗したクエリの SQL 表示](docs/demo.gif)

[主な機能](#主な機能) · [比較](#類似ツールとの比較) · [インストール](#インストール) · [クイックスタート](#クイックスタート) · [使い方](#使い方) · [セキュリティとプライバシー](#セキュリティとプライバシー) · [開発](#開発)

## 対応する Azure サービス

| サービス | ライブログ | 保存ログ |
| --- | --- | --- |
| Azure Container Apps | 対応 | 未対応 |
| Azure Container Apps Jobs | 対応 | Job の実行履歴から閲覧できる |
| Azure App Service Web Apps | 運用スロットに対応 | 未対応 |

Azure Functions と Azure API Management には対応していません。

## 主な機能

- Container Apps、Jobs、App Service の Web アプリのライブログを追えます。一時停止や最新行への移動もできます。
- Job の実行履歴から、保存済みログを KQL なしで開けます。
- Azure の実行一覧に出てこない実行も、過去 30 日分のログが Log Analytics に残っていれば見つけられます。
- ログレベルやキーワードで絞り込めます。
- 長いログを、整形した JSON、SQL、元のテキストで読めます。
- 複数コンテナの Job では、コンテナを切り替えられます。
- ログのコピー、AI エージェント向けプロンプトとしてのコピー、ファイルへの保存、画面のスクリーンショットのコピーができます。
- 選んでいるアプリ、Job、サブスクリプションを Azure portal で開けます。
- `azlogtail --demo` で、Azure なしで試せます。

## 類似ツールとの比較

Azure Container Apps の Job が失敗したら、azlogtail では実行一覧でカーソルを動かすだけでログを見比べられます。エラーを絞り込んで、気になる行の詳細をその場で開けます。クエリを書いたり、別のログ収集基盤を用意したりする必要はありません。

### Microsoft 公式ツール

azlogtail はこれらのツールを置き換えるのではなく、組み合わせて使います。

| ツール | 向いている作業 | azlogtail との関係 |
| --- | --- | --- |
| [Azure CLI](https://learn.microsoft.com/ja-jp/azure/container-apps/log-streaming) | 対象が分かっているログの追従や、スクリプトでの処理 | azlogtail は Azure CLI を使ってログを取得し、対象選択・絞り込み・保存ログのプレビューを加えます。 |
| [Azure Developer CLI（azd）](https://learn.microsoft.com/ja-jp/azure/developer/azure-developer-cli/monitor-your-app) | azd プロジェクトの Application Insights ダッシュボードを開く | `azd monitor` はブラウザーでダッシュボードを開き、azd テンプレートが作成したリソースを前提にします。azlogtail はターミナルの中で、アクセスできる任意のアプリや Job を扱います。 |
| [Azure PowerShell](https://learn.microsoft.com/ja-jp/powershell/module/az.operationalinsights/invoke-azoperationalinsightsquery) | PowerShell スクリプトや Automation Runbook から KQL を実行する | `Invoke-AzOperationalInsightsQuery` は自動化向けにクエリ結果を返します。azlogtail は Job ログのクエリを組み立て、結果を対話的に表示します。 |
| [Azure ポータル・Log Analytics](https://learn.microsoft.com/ja-jp/azure/container-apps/log-monitoring) | 設定やメトリクスの確認、複数のアプリをまたいだログの検索・集計 | azlogtail は選んだ Job の保存済みコンソールログを KQL なしで開けます。自由な条件で集計したり、別の種類のログを調べたりするときは Log Analytics が向いています。 |

### 監視サービス

| サービス | 向いている作業 | azlogtail との関係 |
| --- | --- | --- |
| [Datadog](https://docs.datadoghq.com/serverless/azure_container_apps/)・[Grafana と Azure Monitor](https://grafana.com/docs/grafana/latest/datasources/azure-monitor/) | ダッシュボードの共有や、複数サービスをまたいだ調査 | 連携を設定すると、複数サービスのデータをまとめて調べられます。azlogtail は既存の Azure 環境に接続し、アプリや Job を一つずつ調べます。 |

### OSS のターミナルツール

| ツール | 向いている作業 | azlogtail との違い |
| --- | --- | --- |
| [Az-TUI](https://github.com/IAL32/az-tui) | ターミナルで Azure Container Apps のアプリやリビジョンを確認し、ログを追う、またはコンテナに接続する | 最も近い代替ツールです。Az-TUI はアプリ管理も扱い、azlogtail は Job の実行履歴から保存ログを調べる操作に重点を置いています。 |
| [K9s](https://github.com/derailed/k9s) | Kubernetes のワークロードを一覧から選び、Pod のログを開く | azlogtail は Kubernetes の接続設定を使わず、Azure のサブスクリプション、アプリ、Job、実行履歴から対象を選びます。 |
| [Stern](https://github.com/stern/stern) | Kubernetes の複数 Pod・コンテナのログを同時に追う | azlogtail が追従するのは選択した対象一つです。Job が終了した後も、実行履歴から保存済みのログを開けます。 |
| [lnav](https://github.com/tstack/lnav) | ファイルやパイプから渡したログを読む。JSON の整形や SQLite での検索もできる | azlogtail は選んだ Azure リソースや Job 実行のログを取得します。SQL ビューはログに含まれる SQL を読むための機能です。 |

保存済みログのプレビューには、Container Apps 環境から Log Analytics へ直接ログを送る設定が必要です。Azure Monitor の診断設定を経由するログには対応していません。同じ環境に同名の Job を作り直した後でも、そのワークスペースにコンソールログが残っていれば、過去30日間の実行を探せます。

長いログは詳細を開いて、整形した JSON、元の改行を保った SQL、元のログを切り替えて読めます。詳細を閉じると一覧の元の位置に戻ります。

## インストール

### Homebrew または Malt

```sh
brew install nitaking/tap/azlogtail
```

tap の信頼設定が必要なバージョンの Homebrew では、先に `brew trust nitaking/tap` を実行します。

macOS では、[Malt](https://github.com/indaco/malt) でも同じ [tap](https://github.com/nitaking/homebrew-tap) からインストールできます。

```sh
malt install nitaking/tap/azlogtail
```

登録済みの tap を使う場合は、インストール前に `malt tap --refresh nitaking/tap` を実行してください。Malt は登録時のコミットを使うため、古いコミットには `azlogtail` がない場合があります。

`azlogtail --demo` で動作を試せます。Malt でインストール済みの場合は、tap を更新してからアップグレードします。

```sh
malt tap --refresh nitaking/tap
malt upgrade azlogtail
```

### aqua

`aqua.yaml` にこのリポジトリのレジストリを追加してからインストールします。

```yaml
registries:
  - type: standard
    ref: v4.155.1
  - name: acatail
    type: github_content
    repo_owner: nitaking
    repo_name: acatail
    ref: v0.7.0
    path: aqua/registry.yaml

packages:
  - name: nitaking/acatail/azlogtail@v0.7.0
    registry: acatail
```

```sh
aqua install
aqua exec -- azlogtail --demo
```

aqua のポリシー機能を使っている場合は、先にポリシーファイルで `acatail` レジストリを許可してください。

### その他の方法

macOS と Linux 向けのビルド済みバイナリは [GitHub Releases](https://github.com/nitaking/azlogtail/releases/latest) から取得できます。Go の開発者は `go install github.com/nitaking/acatail/cmd/azlogtail@v0.7.0` でも導入できます。モジュールは Go 1.26 以降でビルドできます。

### acatail からの移行

旧コマンドと既存の設定は引き続き使えます。新しい名前に切り替えるには、インストール方法に合う手順を実行します。

| インストール方法 | 切り替え手順 |
| --- | --- |
| GitHub Releases のバイナリ | `acatail upgrade && acatail migrate` を実行します。`acatail` と同じディレクトリに `azlogtail` が追加されます。 |
| Homebrew | `brew install nitaking/tap/azlogtail` を実行します。 |
| Malt | tap を更新し、`malt install nitaking/tap/azlogtail` を実行します。 |
| aqua | 上の例に合わせてレジストリの `ref` とパッケージ名を変更します。そのあと `aqua install` を実行します。 |
| Go | `go install github.com/nitaking/acatail/cmd/azlogtail@v0.7.0` を実行します。 |

切り替え後は、`azlogtail --version` で確認できます。aqua で入れた場合は `aqua exec -- azlogtail --version` を使います。

Go のモジュールパスと aqua のパッケージ名は、互換性のため `nitaking/acatail` を引き続き使います。

### キャッシュをクリアする

先に `azlogtail` と `acatail` を終了してください。既定の保存先を使っている場合は、Bash または zsh で次のコマンドを実行します。新旧両方のキャッシュをバックアップ先に移すので、旧キャッシュも読み込まれなくなります。

```sh
case "$(uname -s)" in
  Darwin) cache_root="$HOME/Library/Caches" ;;
  Linux)  cache_root="${XDG_CACHE_HOME:-$HOME/.cache}" ;;
  *)      cache_root="" ;;
esac

if [ -n "$cache_root" ] && [ -d "$cache_root" ]; then
  backup="$(mktemp -d "$cache_root/azlogtail-cache-backup.XXXXXXXX")" &&
    for name in azlogtail acatail; do
      if [ -d "$cache_root/$name" ]; then
        mv "$cache_root/$name" "$backup/"
      fi
    done
fi
```

`AZLOGTAIL_CACHE_DIR` または `ACATAIL_CACHE_DIR` で専用の保存先を指定している場合は、そのディレクトリの名前を変更してください。他のツールと共有している場合は、`AZLOGTAIL_CACHE_DIR` に新しい空のディレクトリを指定すると、新しいキャッシュで起動できます。

次の起動時に一覧を取り直します。書き出したログや Azure CLI のログイン状態には影響しません。

## クイックスタート

`azlogtail --demo` を実行すると、Azure に接続せずに操作を試せます。

- サンプルのショップのサブスクリプション、Container Apps、App Service の Web アプリ、12 個のジョブが表示されます。
- ライブログの表示、実行履歴の閲覧、保存済みログの JSON や SQL の確認まで、実際と同じ画面で試せます。

1 つのアプリのライブログだけを見るときは、`azlogtail --live-demo` を実行します。

実際のログを見るには、[Azure CLI](https://learn.microsoft.com/cli/azure/install-azure-cli) をインストールします。

- Job のライブログには `containerapp` 拡張機能が必要です。
- 保存済みのログには `log-analytics` 拡張機能と、対象ワークスペースの読み取り権限が必要です。

```sh
az login
azlogtail
```

## 使い方

起動オプションは `azlogtail --help`、インストール済みのバージョンは `azlogtail --version` で確認できます。画面を開いた後は `?` でキー操作一覧を表示できます。

azlogtail は1日に1回、GitHub で新しいリリースがあるかを確認します。新しい版があれば、終了時に、インストール方法に合った更新コマンドを表示します。GitHub Releases からバイナリを入れた場合は、`azlogtail upgrade` で更新できます。最新版をダウンロードし、`checksums.txt` と照合してから入れ替えます。デモモードでは確認しません。確認を止めるには `AZLOGTAIL_NO_UPDATE_CHECK=1` を設定します。旧変数の `ACATAIL_NO_UPDATE_CHECK` も使えます。v0.7.0 以前では旧変数を使ってください。

サブスクリプションを選んでから、`Container Apps`、`Container Apps Jobs`、`App Service` のいずれかを選びます。文字を入力して一覧を絞り込み、`↑` / `↓` で移動し、Enter で選びます。

一覧は前回の起動時に取得したものをすぐに表示し、裏で Azure から最新の一覧を取り直します。取り直している間は、左下に `⟳ Refreshing` と表示します。届いた一覧に置き換わっても、カーソルは同じ行に残ります。

待ち時間を減らすため、次に開きそうな一覧は先に取得しておきます。

- サブスクリプションを選ぶと、リソースの種類ごとに一覧を並行して取得する
- Job のライブログを開くと、実行履歴と Log Analytics に残っている実行を並行して取得する

開発版では、取得した一覧やワークスペース情報を macOS なら `~/Library/Caches/azlogtail`、Linux なら `$XDG_CACHE_HOME/azlogtail`（未設定時は `~/.cache/azlogtail`）に保存します。新しい保存先に項目がなければ、従来の `acatail` ディレクトリを読みます。保存先は `AZLOGTAIL_CACHE_DIR` で変更できます。旧変数の `ACATAIL_CACHE_DIR` も引き続き使えます。

リソースの一覧は、画面が左右に分かれます。左の一覧で Enter を押すと、右のペインにライブログが流れます。Job の場合は最新の実行のログです。

| キー | 操作 |
| --- | --- |
| Enter | 左で選んだ対象のライブログを右に表示する。別の対象を選ぶと切り替わる |
| Tab | 左の一覧と右のログの間でキー操作の対象を切り替える |
| `z` | 右のログにフォーカスがあるとき、左右表示と全幅表示を切り替える |
| Esc | 左にフォーカスがあるとき、ログを閉じて前の一覧に戻る |
| `F2` | Job 一覧で選んでいる Job の実行履歴を直接開く |
| `h` | 右にフォーカスがあるとき、表示中の Job の実行履歴を開く |
| `c` | 右にフォーカスがあるとき、表示中の Job のコンテナを切り替える。コンテナが複数ある Job だけで使える |

右のログを絞り込んだり検索したりするには、Tab で右に移ってから後述のキーを使います。表示中の対象には一覧で `*` が付きます。

Job のライブログには Azure CLI の `containerapp` 拡張機能が必要です。実行やレプリカが見つからない場合は、その Job の実行履歴を開きます。

App Service では、運用スロットのライブログを表示します。事前に Azure ポータルの「監視」にある「App Service ログ」で、見たいログを有効にしてください。取得には [`az webapp log tail`](https://learn.microsoft.com/ja-jp/azure/app-service/troubleshoot-diagnostic-logs#stream-logs) を使います。Linux の App Service プランによっては、このコマンドが動かない場合があります。

実行履歴では、左でカーソルを合わせた実行のログを右に表示します。Enter または Tab で右に移ると、ログの検索や詳細表示ができます。`z` でログを全幅に広げ、もう一度 `z` を押すと左右の表示に戻ります。`b` で実行一覧にフォーカスを戻せます。

実行一覧にフォーカスがあるときは `F5` で一覧を更新できます。絞り込みと表示中のログを保ったまま、新しい実行を取得します。ログにレプリカが記録されていれば、コンテナ名の横に表示します。

Terraform などで同じ環境に同名の Job を作り直しても、Log Analytics にコンソールログが残っていれば、過去30日分の実行を一覧に表示します。ログから見つけた実行には `Saved logs` と最初のログ時刻を表示します。Azure の実行履歴にもある実行は1行にまとめ、Azure が返す開始時刻と状態を表示します。

コンソールログは実行ごとに最大1,000行です。ログが保存されていない実行や、別のワークスペースに保存されたログは、この一覧からは取得できません。Azure Monitor の診断設定を経由する送信先には未対応です。

履歴のログ画面では、取得結果が0件だった場合、取得に失敗した場合、1,000行の上限に達した場合を区別して表示します。

アプリ名とリソースグループが分かっていれば、一覧を開かずに直接指定できます。Job は `--job` でライブログを、`--execution` で指定した実行の保存済みログを開きます。

```sh
azlogtail my-app -g my-resource-group
azlogtail my-web-app -g my-resource-group --app-service
azlogtail my-job -g my-resource-group --job
azlogtail my-job -g my-resource-group --execution my-job-x1y2z3
```

探したい言葉が分かっているときは、`--filter` を付けると起動時から絞り込めます。画面を開いた後も `/` で変更し、Esc で解除できます。

```sh
azlogtail my-app -g my-resource-group --filter 'connection timeout'
```

| キー | 操作 |
| --- | --- |
| `f` | `ALL`、`INFO+`、`WARN+`、`ERROR+` を切り替える |
| `/` | 大文字・小文字を区別せず検索する。Enter で適用し、Esc で解除する |
| Space | 表示を一時停止・再開する。一時停止中に受信したログの件数は上部に表示する |
| `↑` / `↓` | `↑` で表示を一時停止して過去のログを見る。`↓` で新しい行に戻る |
| Enter | 選択中のログの詳細を開く。詳細では `j`、`s`、`v` で同じログの形式を切り替えられる |
| `End` | 一時停止を解除して最新のログに戻る |
| `v` | メッセージ表示と元のログ本文を切り替える |
| `s` | JSON ログに含まれる SQL を開く |
| `j` | JSON ログを整形して開く |
| `m` | 現在時刻の区切り線を入れる。デプロイや再実行の前後を見分けるのに使う |
| `y` | 選択中のログをコピーする。詳細では、表示中の JSON、SQL、元のテキストをコピーする |
| `p` | 選択中のログと、その前の該当ログ最大50件を、AI エージェント向けの Markdown のプロンプトとしてコピーする |
| `w` | 絞り込みと検索に合うログを、カレントディレクトリのファイルに保存する |
| `o` / `Ctrl+O` | アプリまたは Job を Azure portal で開く。一覧では `Ctrl+O` を使う。実行を選んでいるときは、その Job を開く |
| `Ctrl+S` | 画面のスクリーンショットを PNG 画像としてクリップボードにコピーする |
| `q` | 終了する |

絞り込みと検索は受信済みのログにも適用されます。履歴は直近最大 1,000 行をメモリに保持し、`w` を押したとき以外はファイルに保存しません。

表示対象は一度に 1 リビジョン・1 レプリカ・1 コンテナです。特定の対象を選ぶには `--revision`、`--replica`、`--container` を指定します。既定以外のサブスクリプションを使うには `--subscription` を指定します。

ログレベルはアプリの JSON ログに含まれる `level` や `severity` から判定します。判定できない行は `UNKNOWN` として `ALL` に表示します。標準エラー出力かどうかでは判定しません。

JSON ログのメッセージ表示では、メッセージの後ろにそれ以外の項目を `key=value` の形で並べます。レベルと時刻の項目は除きます。

`sql` 項目があるログは、一覧では `sql=[s SQL]` と表示します。`s` を押すと、元の改行と字下げを保った SQL を読めます。上下キーでスクロールし、左右キーで別の SQL に移動します。Esc を押すとログ一覧に戻ります。

`j` を押すと、JSON のオブジェクトや配列を入れ子に合わせて字下げします。上下キーでスクロールし、左右キーで別の JSON ログに移動できます。トップレベルの `sql` は JSON 表示では折りたたみます。同じログの SQL 本文は `s`、元のログは `v` で読めます。

SQL と JSON の詳細表示では、フッターで読んでいる行の範囲を確認できます。`Home` と `End` で本文の先頭と末尾へ移動します。

MacBook などで専用キーがない場合は、`Space` で次のページ、`u` で前のページへ移動できます。`g` で先頭、`G`（Shift+g）で末尾に移動します。左右にペインが並ぶ画面では、詳細表示中に `z` で全幅に切り替えられます。

ログは次のように色分けします。環境変数 `NO_COLOR` を設定すると、色を付けません。

| 対象 | 色 |
| --- | --- |
| レベル | `ERROR` は赤、`WARN` は黄、`INFO` は緑 |
| 検索に一致した部分 | 橙の太字 |
| JSON の項目名 | 青 |
| 実行履歴の `[コンテナ名]` | コンテナ名ごとに決まった色。赤はエラーと紛らわしいので使わない |
| 実行の状態 | `Succeeded` は緑、`Failed` は赤、`Running` は青 |

## セキュリティとプライバシー

azlogtail は Azure から読み取るだけで、リソースを変更しません。

- **資格情報**：azlogtail はサインイン済みの Azure CLI を呼び出すだけで、独自の資格情報を持ちません。見えるのは、`az login` したアカウントが見られる範囲だけです。
- **実行する Azure のコマンド**：読み取りのコマンドだけです。`account list`、`account show`、`containerapp list`、`containerapp job list`、`containerapp job show`、`containerapp env show`、`containerapp logs show`、`containerapp job logs show`、`containerapp job execution list`、`monitor log-analytics query` を使います。
- **通信先**：Azure のほかに通信するのは GitHub だけです。新しいリリースの確認で1日1回と、`azlogtail upgrade` を実行したときに通信します。テレメトリは送りません。
- **手元に保存するもの**：一覧をすぐ表示するために、リソース名、ID、Log Analytics ワークスペースの ID をユーザーのキャッシュディレクトリに保存します。本人しか読めない権限で保存します。ログの中身は、`w` を押したとき以外はディスクに保存しません。スクリーンショットは、SSH 越しなどでクリップボードを使えないときだけファイルに保存します。
- **リリース**：リリースのアーカイブには、SHA-256 のチェックサムとビルドの来歴の証明（attestation）が付いています。ダウンロードした物の確かめ方と脆弱性の報告先は [SECURITY.md](SECURITY.md) にあります。

## 開発

[mise](https://mise.jdx.dev/) で `mise.toml` に指定した Go をインストールします。

```sh
mise install
mise exec -- go test ./...
mise run demo
```

`mise run demo` はビルドしてデモを開きます。`mise run dev` はビルドして Azure に対して起動します。引数は `--` の後ろに書きます（例：`mise run dev -- my-app -g my-group`）。

画面を変えたら、`docs/demo.gif` を撮り直します。

1. [VHS](https://github.com/charmbracelet/vhs) をインストールします。
2. 上の手順でビルドしたあと、`PATH="$PWD:$PATH" vhs docs/demo.tape` を実行します。

録画にはデモのデータを使うので、Azure のアカウントは要りません。

### 新しいバージョンを公開する

手元でアーカイブとチェックサムを作るには `mise run release:build` を実行します。

1. `origin/main` と同じコミットをチェックアウトします。`nitaking/azlogtail` にタグを push できる権限が必要です。
2. `CHANGELOG.md` に `## [0.2.1] - YYYY-MM-DD` の節を追加してコミットします。リリースノートはこの節から作られ、節がないとワークフローは失敗します。
3. `mise run release -- v0.2.1` を実行します。未使用のバージョンを指定してください。タスクがテストとタグの push を行います。GitHub Actions が、新旧のコマンド名で4つのプラットフォーム向けにアーカイブを公開します。`checksums.txt` とリリースノートも公開します。
4. ワークフローはリリースの `checksums.txt` から Homebrew の Formula を生成し、[tap](https://github.com/nitaking/homebrew-tap) にコミットします。この手順には、tap への書き込み権限を持つトークンをリポジトリの Secret `HOMEBREW_TAP_TOKEN` に登録しておく必要があります。未登録の場合は、リリース公開後に手元で `mise run tap -- v0.2.1` を実行します。`gh` のログインを使って同じ更新を行います。
