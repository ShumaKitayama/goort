# ADR-021: v0.1-P0a Runtime Foundation — Canonical Schema IR・汎用バインダー・モジュール分離

- **ステータス:** Ready for Independent Review
- **日付:** 2026-12-05
- **対象フェーズ:** v0.1-P0a — Runtime Foundation
- **上位仕様:** [goort-RFC-v1.1.md](../rfc/goort-RFC-v1.1.md), [ADR-020-http-foundation.md](./ADR-020-http-foundation.md)

---

## 1. 対象範囲

GOort v0.1-P0a として、Phase 0 で採択された標準 `net/http` + `encoding/json/v2` / `encoding/json/jsontext` 基盤上に以下を構築した。
- ランタイム外部依存ゼロの Go モジュール構成（`github.com/goort-dev/goort` と `github.com/goort-dev/goort/tools` の分離）
- Canonical Schema IR（入力・出力の意味論分離）と `reflect` / `go/types` (`types.Unalias`) 間の Schema Parity
- プリコンパイル型 `Binding Plan`・厳格 JSON 検証・型付き公開 Runtime API・最小 SRE 制御・RFC 9457 エラー契約

P0b 以降（`Sensitive` クロージャ保持、CSRF、OTel、AGC 本実装、Contract Ratchet、OpenAPI/TS 生成、DB/pgx）は一切含めていない。

## 2. 実行環境

- **OS / Kernel:** `Darwin 27.2.0` (`RELEASE_ARM64_T8103 arm64`)
- **CPU:** `Apple M1`（8コア）
- **Go ツールチェーン:** `go1.27.4` (`darwin/arm64`, `GOTOOLCHAIN=auto`)
- **GOMAXPROCS:** 8（デフォルト）
- **tools モジュール固定依存:** `golang.org/x/tools v0.53.0`（`github.com/google/go-cmp v0.6.0` 等はテスト実行時解決）

## 3. Phase 0 保全情報

- **保全コミット SHA:** `942df2800d627d77a2ae22b81a0784687ae73f5a`
- **ローカルタグ:** `phase0-spike`
- **保全内容:** Phase 0 の案A・案B・共通テストスイート・TS E2E・ベンチマーク・`ADR-020-http-foundation.md` を `phase0-spike` タグで保全済み。本線 `main` からは Phase 0 専用コードを削除し、ランタイム依存ゼロを実現した。

## 4. 採用したモジュール構成

- **ルート (`go.mod`):** `module github.com/goort-dev/goort`（`go 1.27.4`、外部依存ゼロ）。`GOWORK=off go list -m all` で単一モジュールのみ出力されることを検証済み。
- **ツール (`tools/go.mod`):** `module github.com/goort-dev/goort/tools`（`go 1.27.4`、`golang.org/x/tools v0.53.0`、`replace github.com/goort-dev/goort => ..`）。
- **Workspace (`go.work`):** `.` と `./tools` を登録。`GOWORK=off` で両モジュールとも独立ビルド・テスト（`-race`）可能であり、`tools/internal/schemaparity` から `github.com/goort-dev/goort/internal/schema` へのクロスモジュール `internal` 参照が成立する。

## 5. Canonical Schema IR の仕様

`internal/schema/ir.go` に定義した `FieldSchema` は以下の属性を独立して保持する。
- `Name`, `Source` (`path|query|header|body|output`)
- `InputRequired`, `InputNullable`, `PresenceDistinguishable`（P0a では 3状態 `Optional` 未実装のため `false`）
- `OutputNullable`, `OutputOmission` (`never|omitzero`)
- `WireFormat` (`string|bool|int32|int64_string|int64_text|float64|rfc3339|array|object|sensitive_string`)
- `Constraints`（`MinInt`, `MaxInt` を `*int64` で保持し `float64` 精度喪失を回避、`MinFloat`, `MaxFloat`, `MinLen`, `MaxLen`, `UUID`, `Email`）
- `Privacy` (`none|sensitive`), `Children`, `Element`

## 6. 入力と出力の意味論

- **`goort:"required"`:** キー／パラメータの**存在**を要求し、ゼロ値（`false`, `0`, `""`）は受理する。空文字禁止は `minLen=1` を使用する。
- **Null と存在状態:** 非ポインタ型の JSON `null` は拒否する。ポインタ型 `*T` は省略と `null` の双方を受理する。Path/Query/Header には JSON `null` 概念を持ち込まない。
- **出力省略:** `json:",omitzero"` のみ対応し、`omitempty` は登録時エラーで拒否する。非 `omitzero` の `nil` スライスはエンコード前に空配列 `[]` へ正規化する。

## 7. JSON 存在・null 検査方式

`internal/binding/json.go` にて二段階検証を実施する。
1. **事前構造走査 (`encoding/json/jsontext`):** UTF-8 検証、ルート `{}` 強制、末尾トークン／多重 JSON 値拒否、全深度での重複キー・未知フィールド・大文字小文字不一致の拒否、非ポインタ型への `null` 拒否、`int64` の数値リテラル拒否と厳格10進整数検証、スタック上のビットセット（64フィールド以下）による `required` 存在判定。
2. **型付きデコード (`encoding/json/v2`):** `jsonv2.Unmarshal(..., jsonv2.RejectUnknownMembers(true))` でデコードし、失敗時は部分構築された入力値を破棄してハンドラーを実行しない。

## 8. 汎用 Binding Plan の設計

`internal/binding/plan.go` により、`goort.New` 登録時に `reflect` と `internal/schema` から不変な `*binding.Plan`（`PathFields`, `QueryFields`, `HeaderFields`, `BodyPlan`, `OutputPlan`）をプリコンパイルする。リクエスト毎のタグ解析や型探索は行わず、特定 Fixture を特別扱いしない汎用実装とした。

## 9. 型付き Runtime API

ルートパッケージ `goort` に以下を実装した（`app.go`, `route.go`, `context.go`, `error.go`, `profile.go`, `sensitive.go`）。
- 認可別ジェネリックビルダー 15種: `{Public,Auth,Tenant}{Get,Post,Put,Patch,Delete}`
- 補助型: `NoInput`, `NoContent`（204 と厳格整合）、`Sensitive[T ~string]`
- `New(opts Options, routes ...Route) (*App, error)`: `http.Handler` 実装、単一 `http.ServeMux` へのフルパス登録（`http.StripPrefix` 禁止）、起動時の重複ID・競合ルート panic 捕捉・不正型・プロバイダー欠落検査。

## 10. 認証・認可パイプライン

`internal/runtime/pipeline.go` にて正準順序を強制する:
1. Panic Recovery → 2. セマフォ負荷制限 (503) → 3. `context.WithTimeout` + `ResponseController` → 4. 認証 (401 + `WWW-Authenticate`) → 5. 限定的 `PathValue` 抽出 → 6. 認可 (403) → 7. `BindRequest`（`MaxBytesReader`・入力源分離・厳格 JSON・制約検証） → 8. ハンドラー実行 → 9. 出力検証・上限付きバッファエンコード。
`testCounters` による 5 カウンタ独立計測で、未認証・権限不足・別テナント時に `DecodeCalls == 0`, `HandlerCalls == 0`, `SideEffects == 0` を実証した。

## 11. エラー契約

- RFC 9457 (`application/problem+json`) に統一し、JSON 構文／型／制約違反／曖昧入力はいずれも HTTP `400` を返却する（`INVALID_JSON`, `INVALID_TYPE`, `VALIDATION_FAILED`, `AMBIGUOUS_INPUT`）。
- `goort.Fail(code)` およびラップされたエラーを `errors.AsType` で抽出し、宣言済み `ErrorSpec`（例: `ORDER_OUT_OF_STOCK` -> `409`）のみ公開、未宣言エラー／panic／エンコード失敗はすべて `500 INTERNAL_ERROR` にマスクする。
- `ServeMux` の 404/405 も `WrapServeMuxErrorResponses` により `Allow` ヘッダーとリダイレクトを維持しつつ RFC 9457 JSON へ変換する。

## 12. SRE 実行時制御

- **プロファイル:** `InteractiveRead`（5s, Body 0, 応答 4 MiB, 同時 32）、`InteractiveWrite`（10s, Body 1 MiB, 応答 4 MiB, 同時 16）。`Options` による明示的上書き可。
- **同時実行:** 待ち行列なし固定セマフォ。上限到達時は即時 `503 OVERLOADED`、正常・エラー・panic・キャンセルのいずれでも `defer` によりハンドラー完了後に permit 解放。
- **サイズ・タイムアウト:** `http.MaxBytesReader`（`Content-Length` 不明のチャンク送信含む 413）、`context.WithTimeout` + `http.ResponseController`（`http.TimeoutHandler` 不使用、`testing/synctest` で協調的キャンセル検証済み）。

## 13. Schema Parity の結果

`tools/internal/schemaparity/parity_test.go` により、`reflect` 経路と `go/types` (`types.Unalias`) 経路を比較した。
- `TestSchemaParity_ByteExactMatch`: 全対応基本型・型エイリアス・名前付き型・ポインタ・スライス・ネスト構造体・`time.Time`・`Sensitive[string]`・全制約を含む `AllSupportedInput` / `AllSupportedOutput` の `CanonicalJSON` が **バイト単位で完全一致 (`PASS`)**。
- `TestSchemaParity_RejectionAgreement`: 21種の非対応型・循環型・匿名埋め込み・カスタムマーシャラー・`IsZero`・不正タグ・重複フィールドケースの拒否判定が **全件一致 (`PASS`)**。

## 14. 受け入れ試験マトリクス

| Group | 対象 | 状態 | 根拠 |
|---|---|---|---|
| A — Module Isolation | ランタイム外部依存ゼロ、独立ビルド・`-race`、クロスモジュール `internal` | `PASS` | `verify_p0a.sh` §1〜§4 |
| B — Schema IR | 対応型、拒否型、タグ、入出力分離、パス/ID、Schema Parity | `PASS` | `internal/schema`, `schemaparity` |
| C — JSON Strictness | 重複キー、UTF-8、未知/大小文字、多重/末尾、null、必須ゼロ値、int64、NaN | `PASS` | `TestGroupC_JSONStrictness` |
| D — Input Isolation | Body 上書き拒否、多値 Query/Header 400、GET Body 禁止、415 | `PASS` | `TestGroupD_InputIsolation` |
| E — Authorization | Public/Auth/Tenant、401/403、Fail-Closed、ゼロ値拒否、5カウンタ=0 | `PASS` | `TestGroupE_AuthorizationAndContextTrust` |
| F — Privacy & Errors | 5センチネル、RFC 9457、409/500マスク、出力Sensitive拒否、既知漏洩観測 | `PASS` | `TestGroupF_PrivacyAndErrors`（既知漏洩は §16 に分離記録） |
| G — SRE & HTTP | 503/解放、413チャンク、synctest、HEAD/204/404/405/Allow、ServeMuxマウント | `PASS` | `TestGroupG_SREAndHTTP` |
| H — Concurrency | 20並行×2ルート、Binding Plan 共有、Race Detector | `PASS` | `TestGroupH_ConcurrencyAndRace` |

## 15. ベンチマーク比較（`GOWORK=off`, `-count=10 -benchtime=1s -benchmem`, Apple M1）

| 指標 | Phase 0 (特化実装) | P0a 目標 | P0a 実測 (`verify_p0a.sh` / 10回) | 備考 |
|---|---:|---:|---:|---|
| `BenchmarkHealth-8` | `4.056 µs/op` | `<= 5 µs/op` | **中央値 `3.343 µs/op`** (最小 `3.288`, 最大 `3.978`), `6,937 B/op`, `31 allocs/op` | Phase 0 より高速 |
| `BenchmarkCreateOrder-8` | `8.241 µs/op` | `<= 10 µs/op` | **中央値 `10.235 µs/op`** (最小 `8.531`, 最大 `14.776`, 事前計測時 `8.774 µs/op`) | 存在/null事前走査を含む。最大値側に熱/バックグラウンド変動あり |
| `CreateOrder` 割り当て量 | `9,769 B/op` | `<= 10,000 B/op` | **`9,610–9,612 B/op`** | 目標達成・Phase 0 以下 |
| `CreateOrder` 割り当て回数 | `70 allocs/op` | `<= 80 allocs/op` | **`70 allocs/op`** | 目標達成・Phase 0 と同等 |

## 16. 既知の未解決問題

- **非公開構造体フィールド内の `Sensitive[string]` の `fmt` 漏洩:** `TestGroupF_PrivacyAndErrors` で再確認した通り、親構造体の非公開フィールドに `Sensitive[string]` を保持して `fmt.Sprintf("%v", parent)` を行うと、`fmt` がメソッドを呼べず `{alice {sentinel.secret.999@example.test} [REDACTED]}` として生値が出力される。P0a を本番用機密保護基盤としては扱わない。

## 17. P0b への引き継ぎ事項

1. `Sensitive[T]` のクロージャ／ハンドル保持方式または静的禁止ルールによる非公開フィールド漏洩の根絶。
2. 認可 Context のリクエスト間再利用防御の強化、`http.CrossOriginProtection` (CSRF) 統合、OTel アダプター、適応的負荷制御。
3. `BenchmarkCreateOrder` の `jsontext` 二段階デコードを単一パスへ統合する最適化余地の評価（安全性の回帰なしを条件とする）。

## 18. 独立再検証手順

```bash
./scripts/verify_p0a.sh
```

生ログは [v0.1-P0a-verification.log](file:///Users/kitayamashuuma/SystemDevelopment/goort/docs/evidence/v0.1-P0a-verification.log) に保存済み。

## 19. 推奨移行判定

**`READY_FOR_INDEPENDENT_REVIEW`**
Phase 0 保全・モジュール分離・Schema Parity・全受け入れ試験（Test Group A〜H）・独立再実行スクリプト・検証ログが揃っており、独立監査を経て P0b へ移行可能な状態である。
