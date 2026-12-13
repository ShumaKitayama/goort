# GOort Repository Guidelines

## 1. OSS Git / GitHub Workflow
- 本リポジトリは OSS として開発しており、GitHub 上を常に最新状態に保つ。
- **定期的なコミット:** 作業の区切り（機能単位の実装完了、テスト通過、ADR/ドキュメント更新など）ごとに、論理的な粒度で必ず `git commit` を行う。
- **プッシュとマージ（独立レビュー前提）:** 一段落ついたタイミングで必ず `git push` を実行し、トピックブランチで PR を作成する。独立レビュー対象の実装フェーズ（P1a-4 以降）では、PR 作成および CI 通過後に `main` へマージせず待機し、独立レビューの承認を得てから `main` へマージする（独立レビュー対象外のドキュメント更新・雑務は CI 通過後にマージしてよい）。
- **提出前の必須条件突き合わせ:** 独立レビュー提出前に「仕様の各必須条件 → 対応テスト → 実行結果」を一周確認する。ルート種別（Public / Auth / Tenant 等）や異常系（欠落・旧版・改変等）を含め、対応テストが仕様条件を実際に裏づけている場合のみ `PASS` とし、未検証項目は `NOT_RUN` として記録する。
- **コミット禁止対象:** 秘密情報（API キー、資格情報）、`node_modules/`、`.DS_Store`、ビルド成果物、キャッシュ（`.goort/cache/`）はコミットしない。
- **未初期化・リモート未設定時:** `.git` や GitHub リモートが未設定の場合は、プッシュ前に設定を確認・案内する。

## 2. Go コーディング規約（`use-modern-go` 常時適用）
- Go コードの作成・編集・修正・リファクタリング時は、毎回必ず **`use-modern-go` スキル**（Modern Go Guidelines CLI）を適用する。
- 編集前に `sh "/Users/kitayamashuuma/.gemini/config/plugins/migrated-settings/skills/use-modern-go/scripts/run-tool.sh" list --file-path <target.go>`（または `--go-version`）を実行し、出力を切り詰めずに全文確認して最新の Go イディオム（`go.mod` のバージョン基準、現在 Go 1.27.4+）に従う。
- ガイドラインをスキップする判断が必要な場合は、事前に同スクリプトの `explain <guideline-id>` で詳細を確認する。

## 3. 仕様・設計ドキュメント索引と保存・校正ルール
- **タスク指示・仕様書の保存ルール:** ユーザーから渡された実装委託仕様書やタスク指示（ファイルまたはチャット指示）は、毎回必ず `docs/rfc/`（または適切な `docs/` 配下）へ保存して管理する。
- **人間向けドキュメントの校正ルール（`humanizer`）:** README・利用ガイド・設計書・コントリビュート手順など、人が読む前提のドキュメントを作成・編集する際は、原則として `humanizer` スキルで文章を校正する（`LICENSE`、ADR、RFC/指示書、証跡ログは対象外）。
- 上位アーキテクチャ仕様: `docs/rfc/goort-RFC-v1.1.md`
- Phase 0 HTTP 基盤選定 ADR: `docs/adr/ADR-020-http-foundation.md`（`net/http` + `encoding/json/v2` 採用）
- P1a 実装委託仕様書:
  - `docs/rfc/v0.1-p1a0-contract-projection-preflight-spec.md`
  - `docs/rfc/v0.1-p1a1-openapi-projection-spec.md`
  - `docs/rfc/v0.1-p1a2-openapi-compatibility-spec.md`
  - `docs/rfc/v0.1-p1a3-typescript-sdk-spec.md`
  - `docs/rfc/v0.1-p1a4-runtime-validation-spec.md`
- P1b 実装委託仕様書:
  - `docs/rfc/v0.1-p1b1-unified-verification-harness-spec.md`
  - `docs/rfc/v0.1-p1b2a-fullstack-developer-example-spec.md`
  - `docs/rfc/v0.1-p1b2b-agent-repair-workflow-spec.md`
