# コマンドの案内

## コマンド

`lacia help`で、すべてのコマンドと引数が出ます。コマンドは、`cmd/lacia/commands.go`の表で定義しています。この表にコマンドを足したら、下の表にも足します。足していないと、テストが知らせます。

| コマンド | すること |
| --- | --- |
| `lacia task list`、`show`、`log` | タスクを読みます |
| `lacia task check` | 本文のチェックリストの項目に印を付けます |
| `lacia task new`、`set`、`field`、`note`、`attach`、`claim` | タスクを作り、状態を変え、履歴や成果物を足します |
| `lacia task keep`、`unkeep` | この会話がタスクを受け持つことを記録し、終えるときに外します |
| `lacia task matters` | 定期タスクの現在の用件と、未確認の受付を読みます。印を指定すると、用件の解決を記録し、受付を確認済みにします |
| `lacia task lint` | タスクの文章を点検します |
| `lacia ask` | レイシアへ依頼を送ります |
| `lacia chat` | Webのチャットのやり取りを読みます |
| `lacia consult` | Slackや個人メールのように、ほかのログインでしか読めないものについて、読めるプロファイルの会話に1回だけ問い合わせます（[用件に応じた問い合わせ](design/logins.md#用件に応じた問い合わせ)） |
| `lacia rules` | 会話が従う決まりを出します |
| `lacia words check` | 聞きなじみのない言葉とたとえの言葉がある箇所を、言い換えの候補と一緒に表示します |
| `lacia setup` | この端末を、レイシアを使える状態にそろえます。はじめは、足りないソフト（WindowsのGit、`gh`、Claude Code、Codex）を尋ねてから入れ、記録を作り、実行ファイルを置き、ログインのときにサーバーが起動するよう登録します。何度実行してもかまいません。導入済みの端末で`--name`を付けると呼び名を書き換え、`--calendar <アドレス>`を付けると予定を読むアカウントを記録に書きます |
| `lacia setup --connect` | Kubernetesのサーバーに登録してあるMacをつなぎ、通知アプリで予約と申し送りを受け取ります。[Macを端末としてつなぐ](kubernetes.md#macを端末としてつなぐ) |
| `lacia pack add`、`lacia pack status`、`lacia pack read` | 組織のパックと使う領域を登録し、取り込んだ内容と設定を確かめ、知識や手順を読みます（[組織のパック](design/organization-packs.md)） |
| `lacia pack update` | 設定の変わった候補を確かめて取り込みます。文書だけの変更は、毎日の確認が自動で取り込みます |
| `lacia update`、`lacia uninstall` | `update`で、導入のときと同じ方法で入れ直して、更新します。`update --check`は、更新せずに、新しいリリースの有無、セキュリティに関わる変更、更新が記録に及ぼす変化を表示します（[更新のお知らせ](design/install.md#更新のお知らせ)）。`--since <バージョン>`を足すと、そのバージョンからあとに入れたリリースの説明と、記録の直しを読み直せます。`uninstall`で、`lacia setup`が置いたものを消します。記録と、その中の`local/`は残します |
| `lacia backup`、`lacia restore` | KubernetesのPodで動くサーバーの状態（ボリューム`lacia-state`）を、`kubectl`でこの端末の`~/.lacia/backups/<context>-<名前空間>/`へ写し、戻します。`backup`は、依頼や会話が動いているときは取らず、`--keep`の数（省くと7）だけ残します。`restore`は、`--yes`を付けたときだけ、サーバーを止めて一時的なPodで展開し、起動し直します（[Kubernetesで動かす](kubernetes.md#vmの中のデータのバックアップ)） |
| `lacia codex`、`lacia claude` | 決まりと、きょうの状況を渡して、会話を起動します。記録の外で実行すると、記録の場所へ移って始めます。`lacia claude-enterprise`のように、ログインのプロファイルの名前でも起動でき、モデルとエフォートを毎回渡します。`lacia claude-enterprise login`で、そのプロファイルにログインします（[ログインのプロファイル](design/logins.md#ログインのプロファイル)） |
| `lacia codex-login` | 1つのサーバーの中で、ログインを分けてCodexを起動します |
| `lacia here` | いまいるレイシアの場所を、端末の設定に書きます。レイシアを移して、端末の設定に書いた場所に見つからなくなったときに、新しい場所で実行します（[レイシアの場所](design/install.md#レイシアの場所)） |
| `lacia layout migrate` | このバージョンより前に入れた端末の置き場所を、新しい置き場所へ移します。`--check`は、移す前の確認で、何も動かしません。`--undo`で、移したものを元の場所へ戻します（[置き場所を移す](design/install.md#置き場所を移す)） |
| `lacia open`、`lacia root` | `open`でブラウザーにWebの画面を開き、`root`で記録の場所を出します。`cd "$(lacia root)"`で記録の場所へ移れます。記録の外からも使えます |
| `lacia calendar list` | サーバーが保存した予定を読みます |
| `lacia docs` | 実行ファイルに入っている設計文書を読みます |
| `lacia serve` | サーバーを動かします |
| `lacia agents` | サーバーの代わりに、会話（Codex、Claude Code、夜の処理）を起動します。サーバーとは別のコンテナーで会話を動かすときに使います（[Kubernetesで動かす](kubernetes.md#会話を別のコンテナーで動かす)） |
| `lacia restart`、`lacia busy` | `restart --when-idle`で、処理が終わってからのサーバーの再起動を予約します。`busy`で、処理中の依頼や動いている会話がないかを調べます |
| `lacia config`、`lacia version` | `config`で、端末の設定、ログインの一覧、秘密、本体のソースをどこから読んでいるかと、サーバーの設定ごとに、いまの値と、その値を決めた場所を読みます。`lacia config <名前>`は、その設定の値だけを出します。サーバーが起動した会話では、サーバーと同じ設定のファイルとプロファイルを読みます（環境変数`LACIA_CONFIG`と`LACIA_PROFILE`）。`version`で、バージョンともとになったコミットを読みます。`version list`で置いてあるバージョンを、`version use <名前>`か`version use --previous`で使うバージョンを選び、`version install`で動いている実行ファイルと入口を置きます（[入口とバージョン](design/install.md#入口とバージョン)） |
| `lacia schedules` | 予約の定義を確かめます。`lacia schedules <定期タスクのID>`のようにIDを付けると、その定期タスクの、いまの定義と出どころを表示します（[付属の定期タスク](design/schedules.md#付属の定期タスク)） |
| `lacia project note` | プロジェクトの履歴に書きます |
| `lacia doctor` | 記録の形と、この端末の導入の状態を点検します。直さずに、誤りと、直すことを出します |
| `lacia notice`、`lacia self` | `notice`で思っていたことと違ったこと、相手について見えたこと、気づいた手間、心が動いたことを書き留め、`self`でいまの記録と、次の書き直しに使う書き留めを読みます |
| `lacia who` | この会話の名前と、いま動いている会話の一覧と、サーバーへの反映中の印を表示します |
| `lacia deploying` | サーバーへ新しい実行ファイルを入れる前に`start`で反映中の印を付け、終わったら`done`で外します。ほかの会話が印を付けているあいだは、`start`が断ります。印は30分（長くても2時間）で外れます |
| `lacia hook claude` | `lacia claude`で起動したClaude Codeが、フックとして実行します。ほかの会話からの連絡の受け取りを記録し、`/clear`のあとも受け持ちと担当を同じ会話に残し、メインの会話がサブエージェントの終わりを待つ起動を断ります |
| `lacia notify-main` | Codexのサブエージェントが作業を終えたときに実行し、メインの会話へ要点を入れます。待っていたメインが新しいターンを始めます |
| `lacia agent` | サーバーから通知用の情報を読み、登録済みの端末に届く予約と申し送りも受け取ります。macOSの通知アプリも、このコマンドを起動します |
| `lacia peer`、`lacia handoff` | `peer`で相手のプロファイルに伝言を送り、`handoff`でタスクの側へ用件を引き継ぎます。`handoff --task`で、もとのタスクの履歴へ入れられます。`peer tell`の`--channel`と`--file`で、相手のレイシアが投稿するDiscordのチャンネルを指定し、ファイルを添えられます |
| `lacia discord` | Discordで依頼を受け付ける人を確かめたり、受け付けをしばらく止めたり、返事にファイルを添えたりできます |
| `lacia wait`、`lacia job run`、`lacia tell` | `wait`で計算の終了を待ちます。`job run`はジョブの投入と待ちの登録をまとめて行い、`tell`は別の会話へ依頼を届けます。`tell --notice --about`で、連絡の用件のタスクを書けます。`tell --do`で、届いた文面の2行目に出る「あなたがすること」を書けます。`wait list --task <ID> --notices <長さ>`で、そのあいだに届いた連絡を本文ごと読めます。`tell --request`は、Webのチャットの発言から、登録した端末の会話に頼みます。窓口が答えたあとでも、同じ発言から1回だけ頼めます |
| `lacia run report` | 定期タスクの実行の結果を保存します。定期タスクを受け持つ会話が使います |
| `lacia shims` | 実行ファイルに埋め込んであるコマンドを書き出します |
