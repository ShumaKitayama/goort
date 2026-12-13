# Contract Gate のレビューイベントでマージ先ブランチを取得する

[PR #44 のレビューイベントで起動した Contract Gate](https://github.com/ShumaKitayama/goort/actions/runs/49093778756) は、マージ先の main を一時参照名 44/merge として扱い、承認情報の照合で失敗した。

- PR イベントでは、レビューイベントを含めてペイロードの pull_request.base.ref をマージ先ブランチとして優先する。
- Merge Queue では merge_group.base_ref を使用する。
- Workflow が PR ペイロードを優先することを回帰テストで確認する。
- トピックブランチから PR を作成し、提出コミットの CI 結果を確認する。
