# 共通仕様

## 画面一覧

| 画面 | 仕様 | デザインのファイル(`project/`) |
| --- | --- | --- |
| ダッシュボード | [dashboard.md](screens/dashboard.md) | `Dashboard` |
| チャット(新しいチャットを含む) | [chat.md](screens/chat.md) | `Main`(承認待ち)、`Chat-Running`、`Chat-Done`、`Chat-Failed`、`Chat-Evidence`、`Chat-New`、`Chat-PermissionMenu` |
| ログイン | - | `Login` |
| トリガー | - | `Triggers` |
| Artifact | - | `Artifacts` |
| PR 自動修正 | [autofix.md](screens/autofix.md) | `AutoFix` |
| サンドボックス設定 | [sandbox.md](screens/sandbox.md) | `Sandbox` |
| 連携 | [integrations.md](screens/integrations.md) | `Integrations` |
| セキュリティガード | [security.md](screens/security.md) | `Security` |
| 設定 | [settings.md](screens/settings.md) | `Settings` |

各ファイルには `-Light` 版がある。本仕様書はダーク版を読んで作成した。

## ヘッダー(高さ 64px)

- 左: ロゴと製品名「AGENT SANDBOX」
- 中央: 画面タイトルと説明。チャットでは「チャット」だけ(説明なし)
- 右: 検索、通知(承認待ちがあるときだけ未読ドット)
- 検索の対象は、チャットでは「チャット、リポジトリ、タスク」、他の画面では「タスク、ログ、PR」

## 左サイドバー(幅 260px)

1. ダッシュボード
2. チャット(新しいチャットでも選択中にする)
3. トリガー
4. Artifact
5. PR 自動修正
6. サンドボックス設定
7. 連携
8. セキュリティガード
9. 設定
10. 接続リポジトリの一覧
11. チャット画面だけ: チャット履歴(開いていないセッション)
12. 下端: ユーザー名と権限、リージョン

ダッシュボード以外の管理画面は、本文の先頭に「ダッシュボード / 画面名」のパンくずを置く。

## レイアウト

- 2 ペイン構成: 左 260px、中央(可変)。チャットの右ペインはない
- 幅が足りないときは折り返す。モバイル向けのデザインはない。

## デザインシステム

値の正は[デザインシステム](https://claude.ai/artifact/GQQ4iLx9KwsVokWJqTWCYb)の `tokens.json` と `README.md`。ここには実装時に守る点だけを書く。

- テーマは `dark`(基準)と `light`。トークン名は共通。コンポーネントは `var(--token)` だけを参照し、色を直書きしない。
- 書体は Noto Sans JP と JetBrains Mono(ログ、差分、パス、ブランチ名)。
- 文字と背景のコントラストは 4.5:1 以上。フォーカスは 2px の実線。
- 画面の言語は日本語、丁寧体。ボタンは動詞で終える。絵文字は使わない。
- `success` の塗りボタンは承認にだけ使う。
- コンポーネント: Icon、Button、StatusBadge、Card、StatCard、Tabs、NavItem、ChatMessage、ProgressList、DiffView、IntegrationRow、FileChangeRow、Composer、ApprovalBar
