# レイシアの開発

作業を始める前に、[開発の決まり](../AGENTS.md)をお読みください。

## コードの書き方

コードが短く、読んで分かり、安全であることを、レビューする人もコーディングエージェントも確かめやすくするための決まりです。

1. よく使う操作から呼び出しをたどり、ふだん通る処理を簡潔にします。足す行にどんな働きがあるかを考えます。空の入力でも同じ処理で正しい結果になるなら、そのまま渡します。たとえば、空のスライスはそのまま`range`に渡せば0回で終わります。空かどうかを先に調べるのは、表示する結果が変わるときや、大きなファイルの読み込みなどを省けるときです。まれな分岐を残すときは、その分岐が守る結果か、省ける手間を説明できるようにします。速さで判断が変わるときは、実際の使い方に近い条件で測ります。変更の説明に、テストを除く行数の増減を書きます。
2. 外へ作用する処理は、決まったパッケージでだけ行います。外部のコマンドの起動は`internal/effect/program`、ファイルへの書き込みは`internal/effect/disk`です。外への通信は`internal/effect/network`です。守られていることは、境界のテスト（`internal/effect/boundary_test.go`）が確かめます。
   - 起動するコマンドを増やすときは、`internal/effect/program/list.go`に足します。インターネットの通信先を増やすときは、`internal/effect/network/hosts.go`に足します。本体が書いてよい場所は、記録と道具の置き場所（`~/.lacia`）だけです。その外に書く場所（常駐の定義、コマンドのリンク、システムの一時ディレクトリー、オーナーさんが設定で決めたログインのホーム、通知アプリのディレクトリー、`lacia shims`の書き先）は、すべて`internal/effect/disk/outside.go`にあります。外に書く場所を増やすときは、ここに足します。
   - 書く場所は、コマンドの処理のはじめに`disk.Dir`として開き、書き込む処理へ渡します。書き込む処理は、その中の相対の名前で書きます。書き込む処理にパスを渡して、その中で開くことはしません。開く箇所の一覧は、[ディレクトリーを開く箇所](design/safety.md#ディレクトリーを開く箇所)にあります。
   - 境界のテストに、例外の一覧はありません。受け持つパッケージの外に1か所でも見つかると、テストが失敗します。
   - 詳しくは、[安全のための仕組み](design/safety.md#外へ作用する処理を集める場所)にあります。
3. コメントには、コードから読み取れない理由と、守っている約束だけを書きます。名前を言い直すコメントは書きません。
4. 関数は、100行以上になったら、分けることを考えます。詰めて短くするのではなく、仕事ごとに分けます。100行以上の関数が新しく増えると、CIが知らせます。CIは止まりませんが、分けない理由を変更の説明に書きます。
5. 同じ仕様を変えるたびに複数の場所を直すなら、その判断を1か所に集めます。用途に合ったコマンド名や引数は残し、引数を整えて同じ実装へ渡せます。たとえば、`lacia codex-<名前>`と`lacia codex --login <名前>`は同じ起動処理を使います。まとめるために呼び出し元ごとの分岐や指定が増えるときは、一緒に変わる部分だけを共有します。
   - 設定の項目、コマンド、ファイルの置き換え、JSONの書き出しは、決まった表か関数を使います。ファイルの置き換えは、`internal/effect/disk`の`WriteFile`です。状態をJSONとして置き換えるときは、同じ場所の`WriteJSON`を使います。Web APIで本文のJSONを読むときは、`internal/web`の`readJSON`を使います。コマンドが文章を引数か標準入力から受け取るときは、`cmd/lacia`の`commandText`を使います。`lacia serve`の設定の項目は、`cmd/lacia/settings.go`の表です。項目を足すときは、表に1行足して、`docs/design/settings.md`の表を、テストの`-update`で書き直します。コマンドは、`cmd/lacia/commands.go`の表です。振り分けと`lacia help`の表示が、この表から出ます。コマンドを足すときは、表に1行足して、[コマンドの一覧](commands.md#コマンド)にも足します。ほかの表と関数は、これから1つずつ用意します。
6. 起きない失敗は、確かめません。実行ファイルに入れたファイルの読み出しや、その場で作った値の変換が当たります。
7. 失敗したあとに何を続けられるかは、依頼の目的と、すでに起きた書き込みや送信から決めます。独立した項目なら、失敗した項目と理由をまとめて知らせ、残りを処理します。以前の値を表示する場合は、いつの値か、どこを更新できなかったかを示します。正常な空の結果には警告は要りません。
   - 保存できていない変更を完了と伝えたり、送ったか分からないものを二重に送ったりするおそれがあれば、その操作を止めます。受け取る側が同じIDの操作を一度だけ実行すると確かめられたときは、同じIDで再試行できます。閲覧権限を失った情報は、以前に取得した値も表示しません。
   - 同じ対処で済むエラーは、その対処を決められる場所で一緒に扱います。失敗の説明は、何をしようとして、どのファイルや相手で失敗したのかが分かる場所で1度だけ付けます。途中の関数は、原因を保って返します。

1番目と4番目は、ぶつかることがあります。長い関数を分けると、行は少し増えます。そのときは、4番目の読みやすさを優先します。共通化する直しでは、呼び出し側も含めた行数と、次に同じ仕様を変えるときに直す場所を見比べます。

## コードを直しながら使う

`lacia`のコードを自分で直しながら使うときは、コードのリポジトリーを、記録のリポジトリーの`.lacia/source/lacia/`にクローンします。記録の`.gitignore`に`/.lacia/source/`の行を書いておくと、このクローンは記録のGitに入らず、サーバーの自動保存にも取り込まれません。行がないときは、`lacia doctor`が知らせます。

```sh
cd "$HOME/records"
git clone <公式のリポジトリーの URL> .lacia/source/lacia
make -C .lacia/source/lacia install
```

- 公式の`main`をそのまま使うときは、上のように公式のリポジトリーをクローンします。フォークで運用するときは、フォークを`origin`、公式を`upstream`にします。自分の変更は`origin`へプッシュし、公式の変更は`upstream`から取り込みます。
- `make install`は、ビルドした実行ファイルを`lacia setup`に渡して置かせ、新しい端末では、クローンの場所を端末の設定の`source`に書かせます。`source`（前のバージョンで入れた端末では`~/.lacia/src`のリンク）がこのクローンを指していれば、`lacia update`も、このクローンを新しくしてビルドし直します。すでに入れてある端末にクローンを足したときは、`make install`は`source`を書かないので、端末の設定に`source = <クローンの場所>`の行を足します。`lacia layout migrate`は、このクローンをレイシアの`local/git/<ホスト>/<組織>/<リポジトリー>`へ移し、`source`を書き換えます。手元の変更があるときは、取得せずに、いまあるものをビルドします。
- 別の環境で動かすサーバーには、ソースを置きません。コミットしていない変更がない状態で、確定したコミットからビルドした実行ファイルだけを送ります。どのコミットで動いているかは、`lacia serve`が起動のときにログへ書く`version`と、Webの画面のいちばん下の「バージョン」で確かめられます。コミットしていない変更を含めて作った実行ファイルでは、バージョンに「（未コミットの変更あり）」と出ます。
- タスクのために作業ツリーを分けるときは、記録の`local/<タスクID>/lacia/`に作ります。たとえば、`git worktree add -b <ブランチ> "$HOME/records/local/T0000/lacia"`のように作ります。`local/`はGitに入りません。取り込みが済んだら、`git worktree remove`で片づけます。

## コードの場所

| 場所 | 中身 |
| --- | --- |
| `cmd/lacia/` | コマンドの受付、サーバーの起動と各機能の初期設定 |
| `internal/task/` | タスクの読み書き、IDの採番、文章の点検 |
| `internal/web/` | Webの画面とAPI |
| `internal/request/`、`internal/codex/`、`internal/claudecode/` | 依頼の順番待ちと、CodexやClaude Codeとのやり取り |
| `internal/schedule/` | 予約 |
| [`docs/builtin/`](builtin/README.md) | 実行ファイルに入れる文面と初期ファイルを置きます。`starter/files/`の中身はMIT No Attributionで使えます |
| `internal/builtin/`、`internal/starter/` | 付属の定期タスクの定義を読み、新しい記録に初期ファイルを書き出す処理を置きます |
| `internal/rules/` | 共通の決まりを読み、記録の側での上書きを反映する処理を置きます |
| `internal/self/` | 自分についての記録 |
| `internal/calendar/`、`internal/gcal/` | 予定の表示と、Google Calendarからの取得 |
| `internal/gitsync/` | Gitへの保存 |
| `internal/discord/`、`internal/daylog/` | Discordとのやり取りと、日ごとのログ |
| `internal/wait/`、`internal/agent/`、`internal/notify/` | 終了を待つ仕事、端末で動く`lacia agent`と通知の処理 |
| `internal/unmerged/` | タスクの作業ツリーに残る、取り込まれていない変更の一覧 |
| `internal/caller/` | コマンドを呼んだ会話の見分け |
| `internal/login/`、`cmd/lacia/shims/` | ログインの違うCodexの呼び分けと、実行ファイルに埋め込んだコマンド |
| `macos/notifier/` | Macのメニューバーのアプリ |
| `scripts/update-holidays.py` | 祝日のデータを取り直すスクリプト |
| `scripts/merge-pr` | プルリクエストを取り込むスクリプト。先頭のコミットを控え、報告されたCIが1件以上あってすべて成功（`pass`）していることと、先頭のコミットが変わっていないことを確かめてから、`gh pr merge --match-head-commit`で取り込みます。確かめられないときは、取り込まずに0以外で終わります。実行されるはずのCIが一覧にそろっているかは、確かめません |
| `tools/metrics/` | テストを除くGoの行数、長い関数、長いファイルを数えるコマンド |
| `.github/workflows/check-pr.yml` | プルリクエストのCI。公開版では`main`へのプッシュでも動きます |
| `.github/workflows/check.yml` | 配布前や手動実行で、Linux、macOS、Windowsの検査を動かすCI |
| `.github/workflows/release.yml`、`Makefile`の`dist` | バージョンのタグごとに、検査を通してから実行ファイル、リリースの一覧、チェックサムの一覧を作り、成果物の証明を付けてリリースにします |
| [`docs/releases/`](releases/README.md)、`tools/releases/` | リリースごとの説明と、それをリリースの一覧（`lacia-releases.json`）にまとめるコマンドです。タグを付ける前に、そのバージョンの説明を書きます。セキュリティ上大きな変化の印も、ここで決めます |
| `internal/update/` | 新しいリリースがあるかの確認と、オーナーさんへ伝えることの組み立て（[更新のお知らせ](design/install.md#更新のお知らせ)） |
| `install.sh`、`install.ps1`、`Makefile`の`install` | 導入に使います。スクリプト（Mac、Linuxは`install.sh`、Windowsは`install.ps1`）は最新のリリースを取得し、`make install`は手元でビルドして、どれも`lacia setup`を呼びます。`install-windows.ps1`は、Windowsでソースから入れるためのものです |
| `docs/install-guide.md`、`docs/images/` | 導入の案内と、その画像です。画像は、合わせて1 MiBまでにします |

## 試し方

```sh
gofmt -l .
go vet ./...
go test ./...
go run golang.org/x/tools/cmd/deadcode@v0.53.0 -test ./...
go run ./tools/metrics -base origin/main
```

開発用リポジトリーでは、レビューに出したプルリクエストと、その後の更新でCIを動かします。Linuxでテストを動かし、コードの整形と静的検査も確かめます。取り込む前に、最新のコミットのCIが通ったことを確かめます。下書きのあいだは手元でテストを動かせます。

導入や常駐など、実際のOSで確かめたい変更では、対象のOSで試すか、GitHub Actionsで`check-full`を手動実行します。配布前にも、ビルドの前に`check-full`で3つのOS向けの静的検査と実際のOS上でのテストを動かします。公開版では、レビューに出したプルリクエストと`main`へのプッシュでも、配布前と同じ検査を動かします。

`deadcode`は、本体からもテストからも呼ばれない関数を挙げます。何か挙がると、`check-full`は失敗します。最後のコマンドは、`main`からの行数の増減と、100行以上の関数、1,000行以上のファイルを出します。サーバーの起動は、`lacia setup`が書く形の設定と記録の初期の中身と、複数のプロファイルを1つのファイルに書く設定の2通りで、テストが確かめます（`cmd/lacia/serve_start_test.go`）。導入のスクリプトは、テストの中に立てた偽のリリースを相手に動かして確かめます（`install_test.go`）。`LACIA_INSTALL_TEST=1`を付けると、このソースからビルドした`lacia`を手元のリリースとして配り、試験用のホームへ1行の導入と`lacia update`を通す試験（`TestInstallFromRelease`）も動きます。`check-full`は、Linux、macOS、Windowsでこれを動かします。最初の3つのコマンドは、`make test`でまとめて動かせます。

別のプロファイルにまたがる伝言と引き継ぎは、仕事用と家庭用の2つのサーバーを同じプロセスに立て、`lacia peer tell`と`lacia handoff`をそのまま通して確かめます（`cmd/lacia/peers_test.go`）。ほかのプロファイルにまたがる機能を足すときも、`startPeers`で2つのサーバーを立てて確かめられます。

`deadcode`の結果は、どのOS向けのファイルを読むかで変わります。CIはLinuxで動くので、macOSで動かすと、Linuxでだけ使われる関数が挙がることがあります。2026-11-28には、`-test`を付けるとmacOSとLinuxの結果は同じでした。`-test`を付けずに測ったときは、`internal/caller`の`parseStat`がmacOSでだけ挙がりました。CIと同じLinuxの結果は、`deadcode`を手元のOS向けに入れてから、`GOOS=linux`を付けて動かすと見られます。`go run`に`GOOS=linux`を付けると、`deadcode`そのものがLinux向けに作られて動かないためです。

```sh
go install golang.org/x/tools/cmd/deadcode@v0.53.0
GOOS=linux "$(go env GOPATH)/bin/deadcode" -test ./...
```
