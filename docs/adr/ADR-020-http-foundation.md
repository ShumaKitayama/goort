# ADR-020: Phase 0 HTTP基盤技術選定（net/http + encoding/json/v2 vs Huma v2）

- **ステータス:** Accepted（案A採用・案B不採用 / No-Go）
- **日付:** 2026-12-05
- **上位仕様:** [goort-RFC-v1.1.md](../rfc/goort-RFC-v1.1.md)（12章 Phase 0 基準）
- **対象範囲:** Phase 0 技術検証スパイク（3ルート: `GET /api/health`, `GET /api/me`, `POST /api/tenants/{tenantId}/orders`）

---

## 1. 実行環境と正確なバージョン

| 項目 | 実測値 / バージョン | 備考 |
|---|---|---|
| Go ツールチェーン | `go1.27.4` (`darwin/arm64`) | `GOTOOLCHAIN=go1.27.4` により導入（標準 `encoding/json/v2`, `encoding/json/jsontext`, `uuid`, `net/http.CrossOriginProtection`, `testing/synctest`, `go/types.Unalias` すべて利用可能） |
| OS / Kernel | `Darwin 27.2.0` (`RELEASE_ARM64_T8103 arm64`) | macOS |
| CPU | `Apple M1` | 8コア |
| `github.com/danielgtaylor/huma/v2` | `v2.41.0` | 案B（Huma v2 公開拡張APIのみ使用） |
| `golang.org/x/tools` | `v0.53.0` | `go/packages` による最小AGC |
| `golang.org/x/mod` / `golang.org/x/sync` | `v0.43.0` / `v0.25.0` | `go.mod` 解決済み間接依存 |
| Node.js / npm | `v26.12.0` / `11.20.0` | — |
| Bun | `1.4.5` | TS E2E スクリプト（`verify.ts`）実行に使用 |
| `@hey-api/openapi-ts` | `0.64.2` | `-c @hey-api/client-fetch` で SDK 生成 |
| `@hey-api/client-fetch` | `0.8.3` | 生成 SDK のランタイム HTTP クライアント |
| `typescript` / `@types/node` | `5.8.2` / `22.13.10` | `npx tsc --noEmit` 型検査で使用 |

---

## 2. 7試験の比較結果マトリクス（案A vs 案B）

すべての試験は同一の契約・フィクスチャ（`spike/fixture`）・期待値（`spike/suite_test.go` および `spike/ts_client_test/verify.ts`）で実施した。

| # | 試験項目 | サブ項目 | 案A (`net/http` + `json/v2`) | 案B (`Huma v2` + 外側MW) | 実測根拠・備考 |
|---|---|---|---|---|---|
| 1 | **JSON Strictness** | 重複キー拒否 | `PASS` | `PASS` | 案Bは `unmarshalJSONUnique` により拒否 |
| 1 | JSON Strictness | 不正UTF-8拒否 (400) | `PASS` | `FAIL` | 案Bは400ではなく422（`amountMicros` 整数期待）を返却 |
| 1 | JSON Strictness | 未知フィールド拒否 (400) | `PASS` | `FAIL` | 案Bは422を返却（400契約不一致） |
| 1 | JSON Strictness | 多重JSON値・末尾ゴミ拒否 | `PASS` | `PASS` | 両案ともハンドラー未実行で拒否 |
| 1 | JSON Strictness | 型不一致拒否 (400) | `PASS` | `FAIL` | 案Bは422を返却 |
| 1 | JSON Strictness | `int64,string` (`9007199254740993`)・`omitzero`・`null` | `PASS` | `FAIL` | **重大:** 案B（Huma v2）は `int64` の `json:",string"` を認識せず、事前スキーマ検証で `"expected integer", "location":"body.amountMicros"` として422で拒否 |
| 2 | **Input Isolation** | BodyによるPath/Header上書き不可 | `PASS` | `FAIL` | 案Bは `amountMicros` 等で422となり正常リクエスト経路での契約未達（またHumaは未知フィールド・多値パラメータの扱いも異なる） |
| 2 | Input Isolation | クエリ複数値拒否 (`?dryRun=true&dryRun=false`) | `PASS` | `FAIL` | 案Bは `queryparam.Get` が先頭値のみを採用し、複数値を曖昧解決して拒否しない |
| 2 | Input Isolation | ヘッダー複数値拒否 (`Idempotency-Key` 重複) | `PASS` | `FAIL` | 案Bは `r.Header.Get` が先頭値のみを採用し、複数値を拒否しない |
| 3 | **Privacy Sentinel** | Case 1〜5（HTTP応答・Problem Details・500マスク・Panic） | `PASS` | `FAIL` | **重大:** 案Bは Case 2（不正メール `SENTINEL_INVALID_EMAIL_999`）の422応答内 `errors[].value` に**生のセンチネル値をそのまま出力（漏洩）**。Case 1/4/5 は `amountMicros` 422エラーによりハンドラー未到達 |
| 4 | **Auth Order & Context Trust** | 未認証(401)・権限不足(403)・他テナント(403)で `DecodeCalls=0`, `HandlerCalls=0`, `SideEffects=0` | `PASS` | `PASS` | 両案とも外側ミドルウェアにより Huma / JSONデコードより先に拒否。ゼロ値 `AuthContext{}`/`TenantContext{}` 拒否も独立テストで `PASS` |
| 5 | **Schema Parity & TS E2E** | AGC (`go/types`+`types.Unalias`) と `reflect` IR一致・非対応型 (`int`,`map`,`any`) 静的拒否・単一OpenAPI 3.1生成 | `PASS` | `PASS` | `schema.GraphDigest` がAGCとランタイム `reflect` で完全一致。`internal/openapi` 単一出力 |
| 5 | Schema Parity & TS E2E | `@hey-api/openapi-ts` SDK からの実HTTP通信（`9007199254740993`, `omitzero`/`null`, 409 `ORDER_OUT_OF_STOCK`, 500マスク） | `PASS` | `FAIL` | 案Aは全6アサーション `PASS`（`TS_E2E_PASS`）。案Bは `ordersCreate` で `422`（`amountMicros` 文字列拒否）により `FAIL` |
| 6 | **SRE & Compatibility** | 同時実行上限超過時の即時503と終了後permit解放 | `PASS` | `PASS` | 案Aは正常完了後のpermit解放まで確認。案Bは外側セマフォで503返却を確認（ただし検証用リクエスト自体は422で早期終了） |
| 6 | SRE & Compatibility | ボディサイズ上限超過時の413 | `PASS` | `PASS` | 両案とも外側 `http.MaxBytesReader` で413を返却 |
| 6 | SRE & Compatibility | `testing/synctest` による `context.WithTimeout` 協調的キャンセル伝播 (504) | `PASS` | `FAIL` | 案Aは仮想時刻進行で504返却を確認。案Bは `amountMicros` 422エラーでハンドラー未到達 |
| 6 | SRE & Compatibility | `go build ./...` 成功・既存 `http.ServeMux` マウント | `PASS` | `PASS` | 両案とも `http.Handler` としてマウントし `/api/health` 200応答を確認 |
| 7 | **Harness Trust（模擬）** | 認可緩和 (`tenant`→`public`)・手動スナップショット改ざん・フィールド削除の検知 | `PASS` | `PASS` | 共通 `internal/ratchet` により3ケースすべて `Decision: BLOCK`, `NextAction: ESCALATE_TO_HUMAN` を返却 |

---

## 3. `Sensitive[string]` の5ケース × 全出力経路の漏洩実測表

`internal/privacy` の `Sensitive[string]`（`raw string` 非公開フィールド、`Reveal()`/`driver.Valuer`/`UnsafeExpose()` 未実装）および案A・案BのHTTP経路における実測結果は以下の通りである。

### 3.1 案A・案B の HTTP 境界（5ケース実測）

| ケース | 注入したセンチネル | 案A: Problem Details / 応答 | 案B: Problem Details / 応答 |
|---|---|---|---|
| Case 1: 正常メール形式 | `sentinel.secret.999@example.test` | **漏洩なし**（201 Created、応答に非含有） | `FAIL`（422 `amountMicros` エラーでハンドラー未到達、当該応答には非含有） |
| Case 2: 不正メール形式 | `SENTINEL_INVALID_EMAIL_999` | **漏洩なし**（400、フィールド名・ルール名のみ返却） | **漏洩あり (`FAIL`)**: 422 JSON の `errors[].value` に `"SENTINEL_INVALID_EMAIL_999"` を生出力 |
| Case 3: 正常メール＋別フィールド不正 (`quantity: 0`) | `sentinel.secret.999@example.test` | **漏洩なし**（400、`body.quantity` エラーのみ） | **漏洩なし**（422、`amountMicros` エラーのみ出力） |
| Case 4: センチネルを含む内部エラー | `SENTINEL_ERR_999` | **漏洩なし**（500 マスク済み応答） | `FAIL`（422 でハンドラー未到達） |
| Case 5: センチネルを含む panic | `SENTINEL_PANIC_999` | **漏洩なし**（500 マスク済み応答） | `FAIL`（422 でハンドラー未到達） |

### 3.2 Go 出力経路別の実測（`TestSuite3_PrivacySentinel/DirectSinks_And_UnexportedFieldBehavior`）

| 出力経路 | テスト内容 | 実測結果 | 漏洩有無 | 備考・v0.1への指針 |
|---|---|---|---|---|
| ① Problem Details（案A） | バリデーション失敗・500マスク | エラー文言にフィールド名とルールのみ出力 | **漏洩なし** | RFC 9457 準拠 |
| ② `slog.Any` | `slog.NewJSONHandler` で `Sensitive` および親構造体を出力 | `"[REDACTED]"` 出力 | **漏洩なし** | `LogValue() slog.Value` が機能 |
| ③ `fmt.Sprintf("%v" / "%#v")`（直接） | `Sensitive[string]` 単体をフォーマット | `"[REDACTED]"` / `privacy.Sensitive([REDACTED])` | **漏洩なし** | `String()` / `GoString()` / `Format()` が機能 |
| ④ ネスト構造体・非公開フィールド | `struct { PublicName string; unexported Sensitive[string]; Exported Sensitive[string] }` を `fmt.Sprintf("%v" / "%#v")` | `%v`: `{alice {sentinel.secret.999@example.test} [REDACTED]}`<br>`%#v`: `...unexported:privacy.Sensitive[string]{raw:"sentinel.secret.999@example.test"}...` | **漏洩あり（非公開フィールドのみ）** | **RFC v1.1 §4.1 の懸念を実測で確認。** Goの `fmt` は構造体の**非公開フィールド**に対して `String()`/`Format()` メソッドを呼び出せず、内部の `raw` 文字列をそのまま出力する。v0.1の静的検査（AGC）では「`Sensitive` を非公開フィールドとして構造体に埋め込むこと」を禁止または警告し、`fmt` 系シンクを非公開ネスト経路の安全保証対象から除外する |
| ⑤ JSON v1 / v2 (`MarshalJSON` / `MarshalJSONTo`) | `encoding/json` および `encoding/json/v2` でシリアライズ | 固定エラー `ErrSensitiveSerialization` を返却しバイト列なし | **漏洩なし** | 出力DTO内の `Sensitive` は AGC でも静的拒否 |
| ⑥ Panic リカバリ（案A） | ハンドラー内でセンチネル文字列付き `panic` | 外側 `recover()` が固定500 Problem Details のみ返却 | **漏洩なし** | スタック・panic値ともに非返却 |

---

## 4. マイクロベンチマークおよび解析時間の実測

### 4.1 HTTP 実行時マイクロベンチマーク（`go test -run=^$ -bench=... -benchmem ./spike/...`）

| ベンチマーク項目 | ns/op | B/op | allocs/op | 備考 |
|---|---:|---:|---:|---|
| `BenchmarkOptionA_Health-8` (`GET /api/health`) | `4,056` | `6,505` | `28` | `net/http.ServeMux` + SRE境界 |
| `BenchmarkOptionB_Health-8` (`GET /api/health`) | `4,330` | `6,996` | `31` | 外側MW + `humago` + Huma処理 |
| `BenchmarkOptionA_CreateOrder-8` (`POST /api/tenants/{tenantId}/orders`) | `8,241` | `9,769` | `70` | 認可 + `json/v2` + バリデーション + 201応答 |
| `BenchmarkOptionB_CreateOrder` | `FAIL` | — | — | `amountMicros` (`int64,string`) が 422 となり完走不可 |

### 4.2 Application Graph Compiler (AGC) 解析時間（`analyzer.AnalyzePackage("..", "./spike/fixture")`）

| 状態 | 実測時間 | メモリ / アロケーション | 備考 |
|---|---:|---:|---|
| **コールド**（空 `GOCACHE`、`1x`） | `1,552.6 ms/op` (`1552594000 ns/op`) | `602,522,128 B/op`, `6,393,221 allocs/op` | `go/packages.Load` による全依存パッケージ初回ロード含む |
| **ウォーム**（既存 `GOCACHE`、`2x` / `3x`） | `809.4 ms/op` 〜 `1,285.0 ms/op` | `603,361,882 B/op`, `6,392,463 allocs/op` | `go/packages` を毎回フルロードしているため、`go/analysis` + `unitchecker` / ディスクキャッシュ未導入の状態では v0.1 目標（warm p95 <= 500ms）を上回る |

---

## 5. RFC v1.1 12章に基づく案B（Huma v2）の Go / No-Go 判定

- **判定:** **No-Go（不採用）**
- **根拠（RFC v1.1 12章の基準との照合）:**
  1. **必須条件の未解決（JSON / Wire 契約不一致）:** Huma v2（`v2.41.0`）は Go の `int64` + `json:",string"`（JavaScript 安全整数超過対策の RFC v1.1 §8.1 必須要件）をスキーマ検証段階で `"expected integer"`（422）として拒否し、正常リクエスト自体を通過させられない。
  2. **PII 漏洩（Privacy 必須条件の重大違反）:** Huma v2 の標準バリデーションエラー（422）は、入力された生値（`SENTINEL_INVALID_EMAIL_999`）を応答の `errors[].value` にそのまま出力してしまい、`Sensitive[string]` の非漏洩契約を破壊する。
  3. **Input Isolation 契約の不備:** 複数値クエリパラメータや複数値ヘッダーの拒否、厳格な `400` Bad Request 統一（Huma は `422` を返す）を公開設定だけでは満たせない。
  4. **保守性・二重スキーマの回避:** Huma v2 でこれらをすべて修正・上書きしようとすると、Huma のバリデータ・エラーフォーマット・JSON処理を事実上すべて置換することになり、「Huma の機能を迂回して実質的に案Aを再実装する」状態（原則6違反）および不要な依存抱え込みとなる。案A（標準 `net/http` + `encoding/json/v2`）の方がコード量・見通し・安全保証のすべてにおいて明確に優位である。

---

## 6. 最終推奨案と v0.1 本実装への残課題リスト

### 最終推奨案
**案A（標準ライブラリ `net/http` + Go 1.27 `encoding/json/v2`）を GOort v0.1 の HTTP 実行基盤として正式採用する。**
案Aは Phase 0 の全7必須試験および TypeScript SDK（`@hey-api/openapi-ts`）による実 HTTP E2E 通信（`9007199254740993` 精度維持、`omitzero`/`null`、RFC 9457 エラーマスク）をすべて `PASS` し、外部 HTTP フレームワーク依存なしで高い実行性能（`CreateOrder` `8.24 µs/op`, `70 allocs/op`）を実証した。

### v0.1 本実装へ進む際の残課題リスト
1. **AGC ウォーム増分解析の高速化（500ms 目標達成）:** 現状 `packages.Load` が毎回 `~809–1,285 ms` かかるため、`go/analysis` + `unitchecker`（`GOCACHE` 活用）およびパッケージ単位のハッシュキャッシュを導入し、warm incremental check の p95 <= 500ms を達成する。
2. **`Sensitive[T]` 非公開フィールドの静的禁止ルール:** 今回実測で確認された「親構造体の非公開フィールドにある `Sensitive[string]` は `fmt` が `%v`/`%#v` で生値を出力してしまう」挙動に対し、AGC に静的診断ルールを追加して非公開フィールドでの `Sensitive` 利用を禁止（`ERROR`）する。
3. **汎用 Input バインダ・バリデータの整備:** Phase 0 では `CreateOrderInput` 向けに特化した案Aのデコード／バリデーションを、`internal/schema` の `FieldSchema` IR（キャッシュ済み `reflect` メタデータ）駆動の汎用バインダへ一般化する。
4. **TypeScript ランタイムデコーダと追加型対応:** OpenAPI 3.1 経由の `@hey-api/openapi-ts` 生成型に加え、実行時応答検証（RFC v1.1 §8.2）と `time.Time` / `float64` / `slice` / ネスト `struct` への対応を拡張する。
5. **CLI / Outer CI 統合:** `internal/analyzer`・`internal/openapi`・`internal/ratchet` を `cmd/goort`（`check`, `snapshot`, `gen`, `diff`, `verify --fast`）へ統合し、保護された CI ゲートとして運用可能にする。
