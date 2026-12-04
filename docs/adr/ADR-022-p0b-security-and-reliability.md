# ADR-022: v0.1-P0b Security & Reliability — 機密保護・認可信頼境界・CSRF・二層SRE・OpenTelemetry隔離

- **ステータス:** Ready for Independent Review
- **日付:** 2026-12-05
- **対象フェーズ:** v0.1-P0b — Security & Reliability
- **上位仕様:** [goort-RFC-v1.1.md](../rfc/goort-RFC-v1.1.md), [ADR-020-http-foundation.md](./ADR-020-http-foundation.md), [ADR-021-p0a-schema-and-binder.md](./ADR-021-p0a-schema-and-binder.md)

---

## 1. 対象範囲

GOort v0.1-P0b として、P0a で構築したゼロ外部依存ランタイム上に、実行時の安全境界（クロージャ保持 `Sensitive`、ライフサイクル付き認可 Context、`http.CrossOriginProtection` CSRF 防御）、信頼性制御（Global + Profile 二層同時実行制限、協調的／非協調的キャンセル処理）、64 フィールド超過境界修正、最小観測境界、独立 `adapters/otel` モジュールを実装した。P0c 以降（AGC 本実装、Ratchet、DB/pgx、OpenAPI/TS 生成）は含まない。

## 2. 実行環境

- **OS / Kernel:** `Darwin 27.2.0` (`RELEASE_ARM64_T8103 arm64`)
- **CPU:** `Apple M1`（8コア）
- **Go ツールチェーン:** `go1.27.4` (`darwin/arm64`, `GOTOOLCHAIN=auto`)
- **GOMAXPROCS:** 8
- **独立モジュール依存:**
  - ルート (`github.com/goort-dev/goort`): 外部依存ゼロ
  - `tools` (`github.com/goort-dev/goort/tools`): `golang.org/x/tools v0.53.0`
  - `adapters/otel` (`github.com/goort-dev/goort/adapters/otel`): `go.opentelemetry.io/otel v1.48.0` (`trace`, `metric`, `sdk`, `sdk/metric`, `semconv/v1.45.0`)

## 3. P0a の保全と再検証結果

- **Phase 0 保全:** タグ `phase0-spike`（コミット `942df2800d627d77a2ae22b81a0784687ae73f5a`）
- **P0a 保全:** タグ `v0.1-p0a-baseline`（コミット `d9fe32aeaaea3f0aa0b2dfe0c4691e5480e4af84`）
- **着手前キャッシュなし再検証 (`-race -count=1`, `GOWORK=off`):** ルート・`tools` ともに全件 `PASS`（`TestGroupF_ResponseControllerCompatibility` のみサンドボックス内ループバック不可時 `SKIP`、非サンドボックス実測で `PASS` 確認）。

## 4. Sensitive 内部表現の比較

| 方式 | 構造 | 非公開フィールド `fmt` 出力 | `BenchmarkCreate` |
|---|---|---|---|
| P0a 直接保持 | `struct { raw T }` | **漏洩**（`fmt` がメソッドを呼ばず `raw` を表示） | `3.59 ns/op`, `0 B/op`, `0 allocs/op` |
| **P0b クロージャ保持** | `struct { get func() T }` | **非漏洩**（`func` ポインタのみ出力、`raw` 文字列不在） | `3.35 ns/op`, `0 B/op`, `0 allocs/op` |

## 5. Sensitive 採用方式と理由

**クロージャ保持方式（`type Sensitive[T ~string] struct { get func() T }`）を採用する。**
非公開フィールドを含む全 `fmt` 書式（`%v`, `%+v`, `%#v`, `%s`, `%q`, `%x`, `%X`, `%d`）および `slog` 経路でセンチネル非漏洩を実測確認し、作成コスト（`3.35 ns/op`）・デコード（`213.8 ns/op`, `64 B/op`, `3 allocs/op`）・フォーマット（`81.1 ns/op`, `16 B/op`, `1 allocs/op`）ともに軽量であるため、外部ストア方式は不要と判断した。なお `get func() T` により `Sensitive` は比較不能（`==` 不可）かつ値コピーは同クロージャを共有する（不変読み取り専用）。

## 6. 出力経路別センチネル試験結果

`internal/privacy/sensitive_test.go`、`regression_test.go`、`adapters/otel/adapter_test.go` で実測した結果:
- **`fmt`（直接/ポインタ/interface/公開・非公開フィールド/多重ネスト/スライス/map値 × 8書式）:** 漏洩ゼロ (`PASS`)
- **`slog`（JSONHandler/TextHandler/`Any`/`With`/`Group`/非公開親構造体）:** 漏洩ゼロ (`PASS`)
- **JSON v1/v2 & TextMarshaler:** すべて固定エラー `ErrSensitiveSerialization` を返し漏洩ゼロ (`PASS`)
- **HTTP エラー境界（バリデーション/不正JSON/宣言409/マスク500/panic/OTel Span・Metric）:** 漏洩ゼロ (`PASS`)
  - ※ `FuzzStrictJSONBody` 実行時に、未知 JSON キー／重複キーのエラー文言へ生キー名が含まれていた点（`unknown JSON field "..."`）を検出し、固定文言へ修正済み（コミット `527d9b6`）。

## 7. 機密情報保護の保証範囲

- **保証対象:** Go 標準出力境界（`fmt`, `slog`, `encoding/json`, `encoding/json/v2`, `encoding.TextMarshaler`, Problem Details, OTel 観測境界）における偶発的露出の抑止、出力 DTO 混入の登録時拒否、`Reveal()`/`Value()`/`UnsafeExpose()` の不提供。
- **保証対象外:** メモリダンプ、`unsafe` 任意メモリアクセス、プロセス侵害、HTTP 生バッファ外部取得、通常 `string` への手動コピー後の利用、任意サードパーティロガーの独自リフレクション、メモリゼロ消去。

## 8. 認可 Context の信頼モデル

`AuthContext` / `TenantContext` にリクエスト単位の `trustState`（`active atomic.Bool`, `operationID`, `principal`, `tenantID`, `permission`）を紐付け、ハンドラー終了時に `defer` で `active.Store(false)` を実行する。
- `Valid()` は `active.Load() && base.Err() == nil` を検査する。
- `Verify(operationID, ...)` はゼロ値・失効済み・キャンセル済みに対して `ErrContextInvalid`、別操作／別テナント／別権限に対して `ErrContextScopeMismatch` を返す。
- `context.WithValue` でラップしても `TenantContext` 型アサーションは成立せず偽造不能。将来の DB アダプター（v0.2）は特権操作前に `Verify` 相当の内部境界検査を必須とする契約とする。

## 9. Principal の不変性

`Identity.Roles` は認証境界（`app.go`）および `AuthContext`/`TenantContext` 生成・`Roles()` アクセサーで `slices.Clone` により防御的コピーを行う。認証後・ハンドラー内でのプロバイダー側またはハンドラー側によるスライス改変が認可状態へ波及しないことを `TestGroupC_PrincipalRolesImmutable` 等で検証済み。

## 10. CSRF 統合方針

標準 `net/http.CrossOriginProtection` を `goort.New` で構築し、`Options.TrustedOrigins` を `AddTrustedOrigin` で登録する（不正 Origin は起動時エラー、任意 Origin や暗黙無効化は禁止）。拒否時は `CSRF_REJECTED`（HTTP 403 `application/problem+json`）を返し、入力 Origin や内部構成を出力しない。

## 11. HTTP 実行パイプライン

正準順序（`internal/runtime/pipeline.go`）:
1. `Observer.Start` → 2. `recover()` → 3. `Global` + `Profile` 二層セマフォ（超過時 `503 OVERLOADED`） → 4. `context.WithTimeout` + `ResponseController` → 5. `CrossOriginProtection.Check`（`403 CSRF_REJECTED`） → 6. `Authenticator`（`401 UNAUTHENTICATED`） → 7. 限定的 `PathValue` 抽出 → 8. `Authorizer`（`403 FORBIDDEN`） → 9. `BindRequest`（`MaxBytesReader`・入力源分離・厳格 JSON・制約検証） → 10. ハンドラー実行 → 11. 出力検証・上限付きバッファエンコード → 12. `Observer` 終了通知 & permit 解放。

## 12. Global / Profile Limiter 設計

- **Global Limiter:** 既定 `48`（`DefaultGlobalConcurrency`、`Options.MaxGlobalConcurrency` で設定可）。
- **Profile Limiter:** `InteractiveRead` 既定 `32`、`InteractiveWrite` 既定 `16`（同一プロファイルの全ルートで共有）。
- `Acquire(global, profile)` は `Profile` 取得失敗時に `Global` を即座に解放し、`Permits.Release()` は `atomic.Bool` (`CompareAndSwap`) により二重解放を防止する。

## 13. タイムアウトとキャンセル

`context.WithTimeout` のみを使用し、`http.TimeoutHandler` は不使用。上流 Context のより短い Deadline・クライアント切断・`ResponseController`（対応・非対応・`Unwrap` ラッパー）を検証済み。

## 14. 非協調的ハンドラーの扱い

`ctx.Done()` を無視するハンドラーは強制終了しない（goroutine リークや無制限生成は行わない）。`defer permits.Release()` によりハンドラーが実際に終了するまで permit を保持し続け、その間の後続リクエストを `503 OVERLOADED` で遮断することを `TestGroupF_NonCooperativeHandlerKeepsPermit` で実証した。

## 15. サイズ制限

- **入力:** `http.MaxBytesReader`（`Content-Length` 不明のチャンク送信含む `413 PAYLOAD_TOO_LARGE`）、未対応 `Content-Encoding` (`415`)、Body なしルートへの Body 拒否 (`400`)。
- **出力:** 既定 `4 MiB` の上限付きバッファでエンコードし、超過・`NaN`/`Inf`・`Sensitive` は部分送信前に `500 INTERNAL_ERROR` へ変換する。

## 16. Schema 境界試験

P0a の `internal/binding/plan.go` にて `len(op.Fields) > 64` の場合も `RequiredMask` が残存し `RequiredIdx` が空だった不具合（先頭64フィールドの `required` がスキップされる）を発見・修正した（コミット `fc05cf3`）。1, 63, 64, 65, 128 フィールド DTO の欠落・重複・null・未知キー試験および 65 フィールドの Schema Parity（`TestSchemaParity_Wide65Fields`）が全件 `PASS`。

## 17. OpenTelemetry アダプター設計

`adapters/otel`（`github.com/goort-dev/goort/adapters/otel`）を独立モジュールとして実装し、ルート `go.mod` の依存ゼロを維持した。呼び出し元から `TracerProvider` / `MeterProvider` / `TextMapPropagator` を受け取り（所有権は奪わない）、`goort.Observer` と `WrapHTTP`（W3C TraceContext 抽出）を提供する。メトリクスは `http.server.request.duration` (s), `http.server.active_requests` (`{request}`), `goort.server.overload.rejections` (`{request}`) の3種。

## 18. ルート情報とカーディナリティ制御

`WithContext` によるリクエストコピーで `r.Pattern` が失われる問題を回避するため、`App` 登録時に確定した正準テンプレート（例: `POST /api/tenants/{tenantId}/orders`）を `RequestInfo` 経由で直接観測境界へ渡す。`User ID`, `Tenant ID`, `Request ID`, 生 URL, クエリ, メール, IP, Token, Cookie は属性に含めない。404/405 も生 URL を記録しない。

## 19. 観測経路の機密保護

`TestGroupG_OTelOverloadAndSentinelProtection` にて、正常・不正JSON・バリデーションエラー・401・403・500内部エラー・panic・503 の全経路で `tracetest.NewSpanRecorder` と `sdkmetric.NewManualReader` を検証し、Span 属性・Status Description・Event・メトリクス属性にセンチネルや高カーディナリティ値が一切含まれないことを確認した。Observer 内の panic も `safeStart` / `safeEnd` で隔離し、permit 解放や応答に影響しない。

## 20. 全受け入れ試験マトリクス

| Group | 対象 | 状態 | 根拠 |
|---|---|---|---|
| Group A — P0a Regression | P0a 全試験、依存ゼロ、独立ビルド、Parity、Race | `PASS` | `verify_p0b.sh` §1〜§3 |
| Group B — Sensitive Protection | クロージャ方式、非公開フィールド、全書式/slog/JSON/エラー | `PASS` | `internal/privacy`, `TestGroupF_PrivacyAndErrors` |
| Group C — Authorization Trust | ライフサイクル、Scope、`Roles` 不変、偽造防止、5カウンタ | `PASS` | `TestGroupC_ContextLifecycleAndScope` 等 |
| Group D — CSRF | `CrossOriginProtection`、13+ケース、403 `CSRF_REJECTED` | `PASS` | `TestGroupD_CSRF` |
| Group E — Load Shedding | Global/Profile 二層、返却、panic解放、二重解放防止 | `PASS` | `TestGroupE_*`, `internal/runtime/limiter_test.go` |
| Group F — Cancellation & HTTP | キャンセル、非協調ハンドラー、`ResponseController`、サイズ制限 | `PASS` | `TestGroupF_*` |
| Group G — Observability | Span/W3C伝播/`http.route`/メトリクス/センチネル非漏洩 | `PASS` | `TestGroupG_*`, `adapters/otel` |
| Group H — Schema Boundary | 1, 63, 64, 65, 128 フィールド、65フィールド Parity | `PASS` | `TestWideDTORequiredBoundaries`, `TestSchemaParity_Wide65Fields` |
| Group I — Module Isolation | 3モジュール `GOWORK=off` ビルド・`vet`・`-race -count=1` | `PASS` | `verify_p0b.sh` §1〜§4 |

## 21. Fuzz Testing 結果（各 5s, `GOWORK=off`）

- `FuzzStrictJSONBody`: 41,858 execs, 82 corpus entries — `PASS`（初期実行で検出した未知キーエコーを修正後再実行で合格）
- `FuzzSensitiveDecode`: 102,839 execs, 132 corpus entries — `PASS`

## 22. 性能比較（Apple M1, Go 1.27.4, `GOWORK=off`, `-count=10 -benchtime=1s -benchmem`）

| 構成 | `Health` 中央値 | `CreateOrder` 中央値 (min–max) | `CreateOrder` B/op | allocs/op |
|---|---:|---|---:|---:|
| Phase 0（特化実装） | `4.056 µs/op` | `8.241 µs/op` | `9,769` | `70` |
| P0a（ADR-021 注記: 生ログ再計算 `3.3525 µs/op` / ADR記載 `3.343 µs/op`） | `3.3525 µs/op` | `10.2345 µs/op` (`8.531–14.776`) | `~9,611` | `70` |
| **P0b（観測無効）** | **`3.4705 µs/op`** (`3.437–3.493`) | **`8.8590 µs/op`** (`8.741–8.994`) | **`9,731`** | **`71`** |
| P0b + OTel (`AlwaysSample`) | — | `14.7620 µs/op` (`14.724–14.870`) | `14,793` | `100` |
| P0b + OTel (`NeverSample`) | — | `12.6650 µs/op` (`12.440–12.834`) | `13,077` | `97` |

※ P0a の ADR-021 に記載された Health 中央値 `3.343 µs/op` と生ログ再計算値 `3.3525 µs/op` の微差は転記時の中央値算出差によるものであり、P0a の生ログ・ADR は不変保全している。P0b（観測無効）は全安全境界有効のまま暫定目標（Health `<= 5 µs/op`, CreateOrder `<= 10 µs/op`, `<= 10,000 B/op`, `<= 80 allocs/op`）をすべて達成した。

## 23. 残存リスク

- `Sensitive[T]` はクロージャ保持により `fmt`/`slog`/JSON 境界の偶発的露出を防止するが、メモリダンプ・`unsafe`・通常 `string` への手動コピー後の漏洩までは防げない。
- `CrossOriginProtection` はブラウザの `Sec-Fetch-Site` / `Origin` とリバースプロキシの正確な `Host` 転送に依存する。
- 非協調的ハンドラーの goroutine 強制終了は行わない（permit 保持と 503 遮断による過負荷保護まで）。

## 24. P0c への引き継ぎ事項

1. Application Graph Compiler (AGC) 本実装、`go/analysis` + `unitchecker`、Package Summary Cache によるウォーム増分解析の高速化。
2. 正準ルート宣言とランタイム登録内容の静的照合、構造化診断 CLI。
3. v0.2 向けの `TenantContext.Verify` を利用する DB アダプター境界設計。

## 25. 独立再検証手順

```bash
./scripts/verify_p0b.sh
```

生ログは [v0.1-P0b-verification.log](file:///Users/kitayamashuuma/SystemDevelopment/goort/docs/evidence/v0.1-P0b-verification.log) に保存済み。

## 26. 推奨移行判定

**`READY_FOR_INDEPENDENT_REVIEW`**
P0a のキャッシュなし再検証・Sensitive 非公開フィールド漏洩解消・認可信頼境界強化・CSRF・二層 SRE・OTel 独立モジュール・64 フィールド超過修正・Fuzz・10 回ベンチマーク・証跡ログがすべて揃っており、独立レビュー後に P0c へ移行可能な状態である。
