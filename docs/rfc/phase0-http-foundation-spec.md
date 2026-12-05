GOort Phase 0 技術検証スパイクの実装と実証

あなたは自律ソフトウェアエンジニアリングエージェント（Actor）として、新Goフレームワーク **GOort**（RFC v1.1内の仮称 `Kairo` を `GOort` / `goort` に読み替えること）の **Phase 0 技術検証スパイク** を実施せよ。

添付（または `docs/rfc/` 配下）の **RFC v1.1** を上位アーキテクチャ仕様とし、以下の委託仕様書および「最優先実行原則」に従って実装・検証・ベンチマークを行い、最終成果物 **`docs/adr/ADR-020-http-foundation.md`** を作成すること。

---

## Phase 0 最優先実行原則（厳守）

1. Phase 0は製品開発ではなく、技術選定の比較実験である。
2. v0.1全体を実装してはならない。指定された3ルートと検証範囲に厳格に限定すること。
3. 使用したGoバージョン、依存ライブラリ、外部ツール（Node/TypeScript/SDK生成器等）の正確なバージョンをすべて記録すること。
4. 案A・案Bに同一の契約、フィクスチャ、期待値を適用すること。
5. 比較対象の両方で実質的に同じ安全機能を有効にすること。
6. Humaの機能を迂回して実質的に案Aを再実装したものを、Huma採用成功として扱ってはならない。
7. テストの期待値を弱体化・改ざんしてはならない。
8. 失敗を隠さず、すべての試験項目について **`PASS` / `FAIL` / `NOT_RUN` / `BLOCKED`** の4値で記録すること。
9. 一方（例：案B）の失敗を理由として、実行可能な他方（案A）の検証を中断してはならない。
10. スキーマの一致は実際のHTTP通信および生成されたTypeScript SDKによる実通信まで検証すること。
11. 必須の前提条件（例：Go 1.27.4未満、`encoding/json/v2` 利用不可、Node実行環境欠如など）が不足する場合は、回避ハックを行わず即座に作業を停止し、**`ESCALATE_TO_HUMAN`** として不足条件と選択肢を報告すること。
12. 未実施のテスト、推測上の性能値、未確認の安全性を実証済みとして報告してはならない。
13. 外部への公開、本番デプロイ、実際の機密情報の利用は禁止する。
14. 最終成果物は「検証コード」「テスト実行結果」「ベンチマーク結果」「`docs/adr/ADR-020-http-foundation.md`」とする。

---

## 1. 環境・リポジトリ構成・スコープ限定

### 1.1 前提環境
- **Go:** 1.27.4以上（`encoding/json/v2`, `encoding/json/jsontext`, `uuid`, `http.CrossOriginProtection`, `testing/synctest`, `types.Unalias` を確認。不足時は即 `ESCALATE_TO_HUMAN`）
- **仮モジュールパス:** `github.com/goort-dev/goort`
- **ビルド互換性:** すべてのGoコードは標準の `go build ./...` および `go test -race ./...` で完結すること。

### 1.2 ディレクトリ構成と実装範囲の厳格な限定
汎用フレームワークとして作り込まず、以下の必要最小限の範囲に限定すること。

```text
goort/
├── go.mod
├── internal/
│   ├── schema/          # 3つの検証用ルートを表現できる範囲の共通Schema IR
│   ├── privacy/         # Sensitive[string] と指定された出力経路の防御実装
│   ├── analyzer/        # 検証用の正準ルート宣言を解析できる範囲の最小AGC（go/packages + go/types + types.Unalias）
│   ├── openapi/         # 正規化Graphから検証用DTOのOpenAPI 3.1を生成する単一出力器
│   └── ratchet/         # 指定された契約変更（認可緩和・改ざん・削除）を検知できる範囲の最小Ratchet
├── spike/
│   ├── fixture/         # 案A・案B共通のDTO、ErrorCode、計測カウンタ付きモックAuth/Tenantプロバイダー
│   ├── option_a_stdlib/ # 案A: net/http + encoding/json/v2 実装
│   ├── option_b_huma/   # 案B: Huma v2（公開拡張APIのみ） + 外側 net/http ミドルウェア実装
│   ├── suite_test.go    # 案A・案B共通の7必須試験（仕様・期待値の弱体化厳禁）
│   └── ts_client_test/  # 生成されたTypeScript SDKから実HTTPサーバーへ通信する最小検証スクリプト
└── docs/
    └── adr/
        └── ADR-020-http-foundation.md


1.3 実装禁止事項（Out of Scope）

⚬ PostgreSQL / pgx / sqlc 連携、実OIDC/JWT認証、UIコンポーネント実装
⚬ 独自JSONパーサー、独自ルーター、SSA汚染解析、MCPサーバー、署名付きAttestation
⚬ Huma v2 のフォーク、unsafe パッケージ、非公開内部フィールドへのリフレクションハック

2. 比較対象アーキテクチャと共通契約

2.1 案A vs 案B

⚬ 案A（option_a_stdlib）:
  ⚬ 単一 http.ServeMux へフルパス登録（http.StripPrefix 禁止）。
  ⚬ Go 1.27 標準 encoding/json/v2（json.RejectUnknownMembers(true) 既定、エラー時は部分デコード構造体を破棄しハンドラー未実行、マニフェスト出力時は json.Deterministic(true)）。
  ⚬ タイムアウトは http.TimeoutHandler を使わず context.WithTimeout + http.ResponseController で制御。
⚬ 案B（option_b_huma）:
  ⚬ 外側（GOort直轄の net/http ミドルウェア）: 同時実行制限（固定セマフォ＋503）、ボディサイズ上限、認証・認可と具象 AuthContext/TenantContext 生成。
  ⚬ 内側（Huma v2）: 公開拡張APIのみを使用。Huma独自のOpenAPI出力を第二の仕様源にしてはならず、OpenAPI 3.1は必ず internal/analyzer → internal/openapi の一本道から生成する。

2.2 共通3ルートとDTO契約（spike/fixture）

1. PublicGet: GET /api/health（第1引数 context.Context）
2. AuthGet: GET /api/me（第1引数 不透明な具象型 AuthContext）
3. TenantPost: POST /api/tenants/{tenantId}/orders（認証＋テナント所属＋権限 orders:create 必須、第1引数 不透明な具象型 TenantContext、成功時 201 Created）

const ErrOutOfStock ErrorCode = "ORDER_OUT_OF_STOCK"

type CreateOrderInput struct {
    Path struct {
        TenantID string `path:"tenantId" goort:"required,uuid"`
    }
    Query struct {
        DryRun bool `query:"dryRun"`
    }
    Headers struct {
        IdempotencyKey string `header:"Idempotency-Key" goort:"required,uuid"`
    }
    Body struct {
        ProductID    string            `json:"productId" goort:"required,uuid"`
        Quantity     int32             `json:"quantity" goort:"required,min=1,max=100"`
        AmountMicros int64             `json:"amountMicros,string" goort:"required,min=1"`
        Note         *string           `json:"note,omitzero"`
        ContactEmail Sensitive[string] `json:"contactEmail" goort:"required,email"`
    }
}

type CreateOrderOutput struct {
    OrderID      string `json:"orderId"`
    AmountMicros int64  `json:"amountMicros,string"`
    Note         *string `json:"note,omitzero"`
    Status       string `json:"status"`
}


⚬ エラー契約: RFC 9457 (application/problem+json)。宣言済み ErrOutOfStock のみ 409 Conflict で返す。未宣言 error や panic はすべてマスクされた 500 とし、raw error・スタック・PIIを一切返さない。
⚬ Sensitive[string]: 公開の Reveal()、Value()（driver.Valuer）、汎用 UnsafeExpose() を実装しない。String(), GoString(), Format(), LogValue(), MarshalJSON(), MarshalJSONTo(), MarshalText() を実装する。

3. 7つの必須検証試験（spike/suite_test.go + ts_client_test）

案A・案Bの双方に対して以下を実行し、各項目を PASS / FAIL / NOT_RUN / BLOCKED で記録すること。

1. JSON Strictness:
  ⚬ 重複キー、不正UTF-8、未知フィールド、多重値、型不一致、末尾ゴミを 400 で拒否し、ハンドラー未実行であること。
  ⚬ 正当な入力、omitzero、int64 文字列表現（9007199254740993 等）が契約通り処理されること。
2. Input Isolation:
  ⚬ JSON Body内に tenantId や Idempotency-Key を混ぜても Path/Headers を上書きできないこと。
  ⚬ 単一値のQuery/Headerに複数値が来た場合に曖昧解決せず拒否すること。
3. Privacy Sentinel（5ケース分離必須）:
  ⚬ 以下の5ケースでセンチネル値を注入し、① Problem Details ② slog.Any ③ fmt.Sprintf("%v" / "%#v") ④ ネスト構造体・非公開フィールド ⑤ JSON v1/v2 ⑥ panic リカバリ の全経路で漏洩有無を実測・正直に記録すること：
    1. 正常なメール形式のセンチネル（例：sentinel.secret.999@example.test）→ 正常処理時の漏洩確認
    2. 不正なメール形式のセンチネル（例：SENTINEL_INVALID_EMAIL_999）→ バリデーションエラー経由の漏洩確認
    3. 正常なメール形式センチネル＋別フィールド（quantity: 0 等）の不正値 → 入力全体がエラーに含まれる問題の確認
    4. センチネルを含む内部エラー → 500マスク確認
    5. センチネルを含む panic → リカバリ時の漏洩確認
4. Authorization Order & Context Trust:
  ⚬ 未認証・権限不足・別テナントのリクエストについて、以下の5カウンタを独立計測し、認可失敗時にJSONデコード・ハンドラー・副作用がすべて 0 であることを証明すること：
    ⚬ Authenticator 呼び出し回数
    ⚬ Authorizer 呼び出し回数
    ⚬ JSONデコード呼び出し回数
    ⚬ ハンドラー呼び出し回数
    ⚬ 副作用の発生回数
  ⚬ ゼロ値 AuthContext{} / TenantContext{} が無効として拒否されることは、独立したユニットテストとして分離検証すること。
5. Schema Parity & TypeScript End-to-End 契約検証:
  ⚬ サポート対象として宣言した型・構文・タグ・テストケースについて、internal/analyzer（go/types + types.Unalias）とランタイム reflect と Graph由来OpenAPI 3.1 と実際のHTTP入出力が一致すること。非対応型（int, map, any）は静的検査で拒否されること。
  ⚬ 生成されたOpenAPI 3.1から @hey-api/openapi-ts（またはバージョン固定の既存TS SDK生成器）でTypeScript SDKを生成し、実際に起動したGoサーバーに対して以下を通信検証すること：
    ⚬ int64 文字列表現とJS安全整数範囲を超える値（9007199254740993）の精度維持
    ⚬ 省略可能フィールド（omitzero）と null
    ⚬ 宣言済みエラー（ORDER_OUT_OF_STOCK / 409）と未知エラー（500）
    ⚬ SDKデコード結果と実HTTP応答の一致
6. SRE & Compatibility:
  ⚬ 同時実行上限超過時の即時 503 とハンドラー終了後のpermit解放、ボディサイズ上限超過時の 413。
  ⚬ context.WithTimeout による協調的キャンセル伝播（testing/synctest 使用）。
  ⚬ 標準 go build 成功、既存 http.ServeMux への http.Handler マウント動作。
7. Harness Trust（模擬）:
  ⚬ 保護された基準スナップショット（.goort/contracts/*.json）に対し、「認可緩和（Tenant→Public）」「スナップショット手動改ざん」「フィールド削除」を模擬し、internal/ratchet が BLOCK 判定＋ nextAction: ESCALATE_TO_HUMAN で拒否すること（※Phase 0では模擬であり、本番CI保護の完了とはみなさない）。

4. 最終成果物：docs/adr/ADR-020-http-foundation.md 記載要件

すべての実行完了後、実測ログのみに基づいて以下を記載した docs/adr/ADR-020-http-foundation.md を作成せよ。

1. 実行環境（Go/OS/CPU/依存パッケージ/TS生成器の正確なバージョン）
2. 7試験の比較結果マトリクス（案A vs 案B、PASS/FAIL/NOT_RUN/BLOCKED 明記）
3. Sensitive[string] の5ケース×全出力経路の漏洩実測表（特に fmt 非公開フィールドの挙動）
4. 同等機能でのマイクロベンチマーク（go test -bench=. -benchmem）とウォーム/コールド解析時間
5. RFC v1.1 12章の基準に基づく案B（Huma v2）の Go / No-Go 判定 と根拠
6. 採用するHTTP基盤の最終推奨案と、v0.1本実装へ進む際の残課題リスト


<USER_SETTINGS_CHANGE>
The user changed setting `Model Selection` from None to Gemini 4 Neon (Medium). No need to comment on this change if the user doesn't ask about it. If reporting what model you are, please use a human readable name instead of the exact string.
</USER_SETTINGS_CHANGE>
