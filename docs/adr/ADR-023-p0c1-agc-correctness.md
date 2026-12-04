# ADR-023: v0.1-P0c-1 — AGC Correctness Foundation（基準オラクル・3投影・4層Parity）

- **ステータス:** Ready for Independent Review
- **日付:** 2026-12-05
- **対象フェーズ:** v0.1-P0c-1 — AGC Correctness Foundation（P0c 第1工程）
- **上位仕様:** [goort-RFC-v1.1.md](../rfc/goort-RFC-v1.1.md), [ADR-020](./ADR-020-http-foundation.md), [ADR-021](./ADR-021-p0a-schema-and-binder.md), [ADR-022](./ADR-022-p0b-security-and-reliability.md)

---

## 1. 訂正注記（ADR-021 / ADR-022 間の P0a `Health` 中央値）

ADR-021 と ADR-022 の間で記載されていた P0a `BenchmarkHealth-8` 中央値について、**ADR-022 記載の `3.3525 µs/op` はレビュー時の転記・計算誤りであり、元の ADR-021 記載の `3.343 µs/op`（10回実測の中間2値 `3.341 µs/op` と `3.345 µs/op` の平均）が正しい**ことをここに明記する（※過去の生ログおよび公開済み ADR は改変しない）。

---

## 2. 対象範囲と実行環境

- **OS / Kernel:** `Darwin 27.2.0` (`RELEASE_ARM64_T8103 arm64`)
- **CPU:** `Apple M1`（8コア）
- **Go ツールチェーン:** `go1.27.4` (`darwin/arm64`, `GOTOOLCHAIN=auto`)
- **GOMAXPROCS:** 8
- **P0b 保全タグ:** `v0.1-p0b-baseline`（コミット `3ced428f617dfda332ba97a2b12afbfb67a1d1f9`）
- **モジュール独立性:** ルート（`github.com/goort-dev/goort`）は外部依存ゼロを維持し、`tools`（`golang.org/x/tools v0.53.0`）および `adapters/otel`（`go.opentelemetry.io/otel v1.48.0`）の3モジュールすべてが `GOWORK=off` で独立ビルド・テスト可能。

---

## 3. `LoadedPackage` 抽象と Fresh 解析ベースライン

P0c-2 でのローダー比較・キャッシュ導入に備え、`tools/internal/agc/loader.go` に `LoadedPackage` 抽象と `Loader` インターフェースを設け、P0c-1 では `FreshPackagesLoader`（`golang.org/x/tools/go/packages`、対象アプリ非ビルド・非実行）を実装した。

### Fresh AGC 解析ベースライン（`GOWORK=off`, `-count=3 -benchtime=1x`）

| Fixture | 規模 | 中央値 (min–max) | B/op | allocs/op | 備考 |
|---|---|---:|---:|---:|---|
| `BenchmarkAGC_SmallFresh-8` | 1 pkg / 3 routes | **`710.69 ms/op`** (`683.99–750.70 ms`) | `617,811,720` | `6,556,621` | `go/packages` による依存型情報の毎回フルロードが支配的 |
| `BenchmarkAGC_MediumFresh-8` | 12 pkgs / 24 routes / 2 Apps | **`692.85 ms/op`** (`614.02–791.56 ms`) | `618,412,336` | `6,564,407` | P0c-2 の Package Summary Cache 導入前の基準値 |

---

## 4. Canonical Application Graph・名前空間・3投影仕様

### 4.1 `(entrypointId, operationId)` 名前空間
- `goort.Options.AppID` が静的定数ならその値を `entrypointId` とし、未指定時は `packagePath.FuncName` をフォールバック識別子とする。
- 同一 `entrypointId` 内の `operationId` 重複および `Method + Path` 競合は `GOORT-AGC-002` (`ERROR`)。
- 異なる `entrypointId` 間（例: `public-api` と `admin-api` における `users.get`）の同一 `operationId` は合法とし、名前空間で分離する。

### 4.2 単一 Graph からの 3 投影（`encoding/json/v2` + `json.Deterministic(true)`）
1. **Contract Projection (`ContractProjection`):** `entrypointId`, `operationId`, `method`, `routePattern`, `successStatus`, `inputSchema`, `outputSchema`, `errorSpecs`, `access`, `privacy` (`sensitiveInputFields`), `reliability` (`profile`, `effectiveLimits`), `csrfContract`（`mechanism`, `trustedOrigins` (動的時は `null`), `bypassPatterns`, `preconditions`, `scope: "goort_app_boundary_only"`）。ソース行番号・ファイルパス・コメント・時刻・コミット SHA を一切含めない。
2. **Structure Projection (`StructureProjection`):** `buildIdentity`, `entrypoints[]`, `operations[]`（`handlerSymbol`, `sourceLocation`, `dependencies[]`）, `orphanRoutes[]`, `packages[]`。
3. **Evidence Projection (`EvidenceProjection`):** 項目別 `Verdict` / `Evidence` / `Enforcement` / `Coverage`、静的解析単体では常に `runtimeRegistryParity.status: "NOT_RUN"`、`diagnostics[]`（`GOORT-AGC-001〜003`, `GOORT-PRIV-001〜003`, `GOORT-AUTH-001〜002`, `GOORT-REL-001`）。

### 4.3 `App.InspectRegistry()` と 4層 Parity (`tools/parity`)
- `goort.App.InspectRegistry()` は実効登録メタデータの防御的ディープコピー `RegistrySnapshot` を返す（`InputSchemaJSON` / `OutputSchemaJSON` は `[]byte`、関数ポインタ・認証情報・公開 HTTP エンドポイントなし）。
- `tools/parity` は公開パッケージ（`github.com/goort-dev/goort/tools/parity`）として Go ソース / AGC Contract Projection / `InspectRegistry()` / P0a `internal/schema` IR の4層を照合し、`MATCH` / `MISMATCH` / `NOT_RUN` を返す。

---

## 5. 受け入れ試験マトリクス（Group A〜H）

| Group | 検証内容 | 状態 | 根拠 |
|---|---|---|---|
| A: ベースライン健全性 | 3モジュール `GOWORK=off` + `-count=1 -race` 全通過、ルート外部依存ゼロ | `PASS` | `verify_p0c1.sh` §1〜§4 |
| B: InspectRegistry 防御性 | 返却値改変耐性、関数ポインタ/IF/認証情報不在、公開エンドポイント不在(404) | `PASS` | `registry_test.go` (`TestGroupB_InspectRegistryDefensiveAndSafe`) |
| C: Small & Medium 正確性 | Small (3ルート) / Medium (12 pkg, 24ルート, 2 App, `users.get` 分離, 孤立1) 抽出漏れゼロ | `PASS` | `agc_test.go` (`TestGroupC_*`) |
| D: 3投影の決定性と分離 | コメント/行移動前後で `ContractProjection` バイト/ダイジェスト完全不変、`StructureProjection` 行番号のみ更新 | `PASS` | `agc_test.go` (`TestGroupD_*`) |
| E: 静的規約・ネガティブ | `AGC-001〜003`, `PRIV-001〜003`, `AUTH-001〜002`, `REL-001` 陽性/陰性、非公開Sensitive非誤検知、Exit 0/1/2 | `PASS` | `agc_test.go` (`TestGroupE_*`) |
| F: 4層 Runtime Parity | Small/Medium `MATCH`、5種ネガティブケース（未登録・Permission・Path・ErrorSpec・build tag）`MISMATCH`、静的単体 `NOT_RUN` | `PASS` | `parity_test.go` (`TestGroupF_*`) |
| G: ランタイム性能無回帰 | `Health` 中央値 **`2.597 µs/op`** (目標 `<=5`), `CreateOrder` 中央値 **`5.963 µs/op`** (目標 `<=10`), `9,733 B/op`, `71 allocs/op` | `PASS` | `verify_p0c1.sh` §5 (10回実測) |
| H: モジュール独立性 | ルート・`tools`・`adapters/otel` すべて `GOWORK=off` ビルド/`vet`/`-count=1 -race` 通過 | `PASS` | `verify_p0c1.sh` §1〜§4 |

---

## 6. P0c-2（Incremental Analysis Engine）への引き継ぎ課題

1. **ローダー高速化:** Fresh `go/packages` ロード（`~690–710 ms`）に対する `go list -compiled -export -deps` + `gcexportdata` ローダー比較と `LoadedPackage` 実装の最適化。
2. **Package Summary Cache と Merkle 無効化:** パッケージ単位の型・境界サマリーキャッシュにより warm incremental check の目標 `p95 <= 500 ms` を達成する。
3. **Large Synthetic ベンチマーク:** 100パッケージ・300ルート規模での 100回試行 `p95` 計測。
