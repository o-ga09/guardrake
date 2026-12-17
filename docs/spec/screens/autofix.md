# PR 自動修正

guardrake が作成した Pull Request(`agent/task-<番号>`)で CI が失敗したとき、またはリポジトリの `OWNER` からレビュー指摘を受けたときに、自動で修正案を作成・適用する機能の状況を確認する画面。

## 表示する情報

API(`GET /autofix`)から、PR が作成済みかつ Auto-fix の状態(`autofix_status`)を持つタスクを新しい順に一覧表示する。

### 集計カード

| カード | 内容 |
| --- | --- |
| 自動修正の対象 | `awaiting_approval` と `fixing` の合計件数 |
| 承認待ち | `awaiting_approval` の件数と対象 PR 番号 |
| 修正の結果 | `applied` と `discarded` の合計件数(内訳付き) |
| 上限に達した PR | `limit_reached` の件数と対象 PR 番号(人の対応が必要) |

### 一覧テーブル

| 列 | 内容 |
| --- | --- |
| Pull Request | `#<PR番号> <タイトル>` とブランチ名(`agent/task-<番号>`) |
| きっかけ | 直近の起動理由(`CI が失敗: <check 名>` / `レビューの指摘: <reviewer>` / ログ取得失敗の理由) |
| 状態 | 状態バッジ(語と色で表示) |
| 試行 | `<attempt> / 5`(上限は 1 PR あたり 5 回固定) |
| 更新 | 最終更新日時 |

## 状態

| 値 | 表示ラベル | 色 | 意味 |
| --- | --- | --- | --- |
| `fixing` | 修正中 | info | Auto-fix のワークフローを実行中 |
| `awaiting_approval` | 承認待ち | warning | 権限レベル `ask` で修正案を作成し、人の再承認を待機中 |
| `applied` | 反映済み | success | 既存 PR のブランチ先頭へ新しい commit を push 済み |
| `discarded` | 破棄 | neutral | 再承認待ちで人が破棄した、または進行中・承認待ちのまま PR がクローズされた |
| `limit_reached` | 上限に到達 | danger | 試行回数が 5 回に達したため自動起動を停止(人の対応が必要) |

## 操作と権限レベル

- 再承認・破棄の操作は既存の[チャット画面](chat.md)で行う(専用の詳細画面は持たない)。
- 起動可否と再承認の要否は、タスクに最後に指定された[権限レベル](chat.md#権限レベル)に従う(`plan` は起動しない、`ask` は再承認を要求、`auto_edit` / `bypass` は再承認なしで既存 PR へ追加 commit)。
