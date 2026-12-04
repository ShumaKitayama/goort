# goort (仮称) — RFC v1.1

**The Harness-Native Fullstack Framework for Go**

> Build with AI. Ship with evidence.

- 文書版: RFC 1.1（RFC 1.0を置き換える設計ベースライン）
- 対象: goort v0.1 以降の実装基準
- 日付: 2026-12-04
- 状態: Round 1〜7と外部検証を統合した実装前仕様。アーキテクチャ原則を確定。HTTP基盤の選択はPhase 0の実証結果による。
- 注意: 本書は仕様であり、実装、実測、セキュリティ監査の完了を意味しない。旧v0.0.1はこのRFCに準拠していない。
- goortは仮称。同名・類似名の衝突リスクを踏まえ公開前に名称、商標、module path、配布名を調査・確定する。本文中のgoort、.goortも仮の表記。
- 外部調査は問題設定と技術候補を支持する材料であり、製品の優位性の実測ではない。未確認の市場統計や研究結果を採用判定の根拠にしない。旧v0.0.1の構成監査と本仕様の実装検証を区別する。

## 1. ビジョン

AIが継続的にアプリケーションを変更しても、型、セキュリティ、互換性、信頼性を検証し、何を確認したのかを説明できるGo開発基盤を作る。

主戦場はHTTPルーターのナノ秒競争ではない。AIが依頼を受けてから、正しい変更を検証し、本番投入できる成果物に到達するまでの時間・トークン・リスクを最小化する。

三原則:

1. **AI-Native / Harness-Native**: 型による制約、構造化フィードバック、独立した判定を標準装備し、人間とAIが同じ検証可能な開発環境を利用する。
2. **SRE-by-Design**: 安全な実行時既定値、品質ゲート、互換性検証、証拠に基づくリリース。
3. **Go-Native**: 標準net/http、型、context.Context、標準go build、透明性、段階導入。

### 1.1 非目標

- 独自HTTPパーサー、ルーター、JSON codec、ORM、暗号・認証プロトコルの再実装。
- 独自UIエンジン、React代替、フロントエンドルーター、独自状態管理。
- 他社フレームワークの任意のコードに対する万能静的解析。
- 任意のGoプログラム、全業務要件、全実行経路の完全な安全性証明。
- 独自CI/CDプラットフォームやクラウドの提供を必須にすること。
- LLM推論、独自コーディングエージェント、モデル選択、汎用オーケストレーター、会話記憶、IDE、汎用コード検索の再実装。
- 仕様を人がGoコードと別に記述するIntent Graph、routes.json、巨大YAML、魔法コメント。

次世代の競争優位は、標準ツールチェーンで実行できるアプリの**継続的な変更検証**を、一貫したGo/TS/DB/運用契約へ結び付けることに置く。競合が実装できないという断定はせず、採用容易性と実測によって優位を検証する。

### 1.2 Harness-Native Architecture

独自投資は三つの柱へ絞る。

| 柱 | 提供価値 |
|---|---|
| Constraint | 型、正準API、実行時境界で危険な実装を選びにくくする |
| Feedback | GraphのProjection、構造化診断、Ratchet差分、短い検証ループ |
| Trust | 変更主体から独立したOracle、承認、実行証跡 |

ContextとEvaluationはFeedback/Trustの構成機能。Environmentは標準go test、synctest、必要に応じCompose/Testcontainers等を利用し、Knowledgeは100行以内を目安とする薄いAGENTS.mdとバージョン付き文書の索引。ドリフトを検査するが、第二の仕様源を作らない。

**Actor / Oracle & Projection分離:** 人間、Codex、Claude Code、Cursor等のActorは計画、編集、実行、修正を行う。goortはアプリ固有の構造を提示し、宣言された契約と実行した検証に基づく判定を返す。Oracleは未知の業務要件や全プログラムの正しさを知る万能判定器ではない。性能等の観測は環境・反復・許容範囲付きで評価する。

Inner HarnessはActorが利用するローカル開発環境。Outer HarnessはActorから検証規則・承認権限を分離した独立CI。Innerの自己申告を最終承認にしない。ネットワーク、実行権限、検証済み範囲を明示する。

## 2. 最終アーキテクチャ

```mermaid
flowchart LR
    SRC["通常のGoソース"] --> AGC["Application Graph Compiler"]
    SRC --> GO["go build / go test"]
    AGC --> IR["正規化Application Graph"]
    IR --> L["操作別Contract Snapshot"]
    IR --> OAS["OpenAPI 3.1"]
    OAS --> GEN["TypeScript SDK / Runtime validation"]
    OAS --> DIFF["oasdiff"]
    DIFF --> R
    IR --> D["Inner Harness / CLI"]
    D --> ACT["Actor: 人間 / AI"]
    ACT --> SRC
    BASE["承認済みSnapshot"] --> R["Contract Ratchet"]
    L --> R
    R --> V["Outer Harness: 独立検証ゲート"]
    GO --> APP["標準net/httpバイナリ"]
    APP --> V
    GEN --> FE["React/Vite/Next.js"]
    FE --> V
    V --> A["検証結果 / Attestation"]
    A --> DEP["信頼されたDeployment Gate"]
```

goort本体は、小さなランタイムと、ビルド前・CIで動くコンパイラに分離する。

| 要素 | 責務 | 本番バイナリ |
|---|---|---|
| core | HTTPアダプター、入力、認可、エラー、PII、SRE境界 | 必要 |
| compiler | Go解析、正規化IR、診断、型契約 | 不要 |
| ratchet | Snapshot生成、差分、レビュー規則 | 不要 |
| generator | Graph→OpenAPI、既存TS生成器・差分ツールへの接続 | 不要 |
| verify | 検証計画、テスト結果、証跡 | 不要 |
| CLI / MCP | 人間・AIとの機械可読インターフェース | 不要 |
| adapters | OTel、PostgreSQL、TanStack、将来ストリーム等 | 選択時のみ |

契約・認可・PII・SREの中核は標準ライブラリ優先。HTTP実行基盤はPhase 0でHuma v2とnet/http上の最小実装を比較し、一方式だけ採用する。Huma採用時は実際のランタイム依存とし、stdlib-onlyとは称さない。公開境界は一つで、Huma直接登録を第二の検証済み経路としない。コンパイラはGo公式x/tools等を利用し、OTel・pgxは選択式adapterへ分離。ランタイムはCLI、MCP、Graph、Snapshotをロードしない。

**Zero Mandatory Toolchain Lock-in:** goort CLIをインストールしなくても、通常のGoモジュール依存を解決すればgo build / go testで動作する。goortライブラリ自体への依存は残る。go buildの成功をgoortの全契約を満たした証明とは呼ばない。

v0.1の最小対象はGo 1.27.4（2026-12-04時点の基準）。リリース時はサポート中の最新セキュリティパッチも検証する。encoding/json/v2、jsontext、uuid、http.CrossOriginProtection、testing/synctest、goroutineleakを活用可能とする。実験的runtime/secretは必須にしない。ジェネリックメソッドも使用可能だが、v0.1の正準構文は既存のジェネリック関数を維持し、二重パターンを増やさない。

## 3. Go公開API

以下は実装するAPIの設計シグネチャ・使用例。例は実装済みコードではない。

### 3.1 認可別の型付きルートビルダー

メソッドごとにPublic / Auth / Tenantのビルダーを用意する。

```go
func PublicPost[I, O any](
    spec PublicSpec,
    handler func(context.Context, I) (O, error),
) Route

func AuthPost[I, O any](
    spec AuthSpec,
    handler func(AuthContext, I) (O, error),
) Route

func TenantPost[I, O any](
    spec TenantSpec,
    handler func(TenantContext, I) (O, error),
) Route
```

GET、POST、PUT、PATCH、DELETEの各ビルダーをv0.1で提供する。実装は共通の内部関数に委譲する。任意HTTPメソッドは将来拡張。GET/HEAD等のHTTP挙動は標準ServeMuxのセマンティクスを基準にテストする。

- Routeは外部で任意のハンドラーを代入できない不透明な値。
- PublicSpec、AuthSpec、TenantSpecを分け、認可水準をSpecの任意フラグにしない。
- IDは必須。操作IDは安定して保持し、URL変更で自動生成し直さない。
- AuthSpecは認証だけ、または定数Permissionを指定した認可を表現する。
- TenantSpec.Permissionは必須。認証、テナント所属、Permission確認の全てを実行時に要求する。
- 一つの成功HTTPステータスを指定する。200/201等のJSON成功応答、204はNoContent型の組み合わせに制限。
- ルート間のID、メソッド/パターンの重複や競合はcheckおよびNew時に拒否する。
- handlerの成功・エラーは、goortが定めるレスポンス処理経路のみから送信する。

ルート定義の例:

```go
const ErrOutOfStock goort.ErrorCode = "ORDER_OUT_OF_STOCK"

type CreateOrderInput struct {
    Body struct {
        ProductID string                  `json:"productId" goort:"required,uuid"`
        Quantity  int32                   `json:"quantity" goort:"required,min=1,max=100"`
        Email     goort.Sensitive[string] `json:"email" goort:"required,email"`
    }
}

type CreateOrderOutput struct {
    OrderID string `json:"orderId"`
    Status  string `json:"status"`
}

func Routes(orders *OrderHandler) []goort.Route {
    return []goort.Route{
        goort.TenantPost(
            goort.TenantSpec{
                ID:         "orders.create",
                Path:       "/api/orders",
                Permission: "orders:create",
                Profile:    goort.InteractiveWrite,
                Status:     http.StatusCreated,
                Errors: []goort.ErrorSpec{
                    {
                        Code:   ErrOutOfStock,
                        Status: http.StatusConflict,
                        Type:   "https://example.com/problems/out-of-stock",
                        Title:  "Product is out of stock",
                    },
                },
            },
            orders.Create,
        ),
    }
}

func (h *OrderHandler) Create(
    ctx goort.TenantContext,
    in CreateOrderInput,
) (CreateOrderOutput, error) {
    return h.service.Create(
        ctx,
        ctx.TenantID(),
        in.Body.ProductID,
        in.Body.Quantity,
        in.Body.Email,
    )
}
```

この例はサービスDIとサービスのビジネスロジックを省略したAPI契約の使用例であり、単独では実行用プログラムではない。example.comは例示用。DBトランザクションと冪等性の自動保証はv0.2以降であり、上記のWriteプロファイルだけでは保証されない。

### 3.2 型付きContextと認証・認可の信頼境界

AuthContextとTenantContextは標準context.Contextを実装する**不透明な具象型**とする。内部フィールドは非公開。任意のcontext.Contextを埋め込んだ公開インターフェースを認証済み証明として信用しない。

- AuthContextは検証済みPrincipalを持つ。
- TenantContextは検証済みPrincipal、現在のテナント、許可された操作を持つ。
- 公開コンストラクターによる任意Principal/Tenantの生成は禁止する。
- Goの型はゼロ値を生成できるため、ゼロ値はcredentialとして無効であり境界アダプターで拒否する。Context accessorはゼロ値を有効なidentityと扱わず、panicで認可処理を代用しない。実装済みの認証情報を持つかは実行時にも検査する。
- Auth/Tenantビルダーは、それぞれの具象Contextを受け取るhandlerと結び付く。不一致はGoの型検査で拒否する。
- 実行時にAuthenticator/Authorizerによって認証・認可し、成功時にのみContextを生成してhandlerへ渡す。
- Principal、テナントIDを生リクエストのBody/Headerから取り出した値だけで信頼しない。v0.1は認証プロバイダーが検証した有効なactive tenantと、認可プロバイダーの所属・権限判断を使用する。
- Authenticator/Authorizerは依存注入。goortは認証プロトコルを自作しない。プロバイダーの正しさ、設定、署名検証等は信頼境界または独立テストの対象である。不明な認証状態、欠落したprovider、エラーは許可に変換しない。
- 認証失敗/認可拒否の場合はhandlerを呼ばない。内部provider障害は安全にマスクし、未認証の扱いと区別する。
- 下流の通常のGo関数にはcontext.Contextとして渡せる。DBのような特権アダプターは必要に応じて有効なscopeを別途要求する。
- Public handlerにTenantContextを直接要求する型は許さない。ただし任意のGo内部コードから特権操作を呼ばないことまでは、型だけでは証明できない。

ドメイン内部の処理は純粋Go。goort型の利用はHTTP、データ保護、実行時境界に限定することを推奨する。ドメインがネットワーク・DB・ログへ直接アクセスしても安全と保証するものではない。

### 3.3 入力分離とバインディング

入力型は名前付きstructとし、以下のセクションだけを許可する。

```go
type CancelOrderInput struct {
    Path struct {
        OrderID string `path:"orderId" goort:"required,uuid"`
    }
    Query struct {
        Notify bool `query:"notify"`
    }
    Headers struct {
        IdempotencyKey string `header:"Idempotency-Key" goort:"required,uuid"`
    }
    Body struct {
        Reason string `json:"reason" goort:"required,maxLen=500"`
    }
}
```

この例のIdempotency-Keyは入力としての存在・形式のみを表す。実際の重複実行防止はv0.2の独立した冪等性契約が必要。

規則:

- Path、Query、Headers、Bodyのうち必要なもののみ宣言。
- Pathはルートの変数名と一対一に対応。標準ServeMuxのPathValueから取得する。
- QueryはURLクエリ、HeadersはHTTPヘッダー、BodyはJSONからのみデコードする。
- Bodyのデコード先はBodyフィールドに限定。Path/Header等に書き戻すことはできない。
- Content-Lengthの自己申告に依存せず実際の読み込み量を制限。
- Bodyがないルートで意図しないBodyを受理しない。GETはBodyを認めない。
- JSON Content-Typeを検査。単一JSONオブジェクトを要求し、未定義フィールド、重複キー、不正UTF-8、異常形式、余分な値を拒否。encoding/json/v2とRejectUnknownMembers(true)を基本とし、独自JSON parserを作らない。エラー時は部分的にデコードされた入力を破棄しhandlerを呼ばない。
- v2のomitempty/omitzero、nil slice、stringタグ、埋め込み等とwire IRを一致させる。生成物は明示的に決定論的エンコード。未知field拒否は契約とし、互換モードを将来追加する場合もルート/バージョン単位でRatchet対象にする。
- 大文字小文字の違いによるJSONキー衝突を禁止し、入力キーは宣言されたwire名と一致すること。
- Path/Query/Headerの単一値に複数値が来た場合は曖昧な優先順位で解決せず拒否する。Header名の比較はHTTP仕様に従う。
- v0.1は有限の型とバリデーションタグ（required, min, max, minLen, maxLen, uuid, email）に絞る。数値のmin/maxと文字列長を混同しない。文字列の長さにはmaxLenを用いる。
- 検証エラーは失敗したfield名・ruleのみを既定で返し、Sensitiveの入力値をechoしない。requiredはキー/パラメータの存在およびnull禁止。bool=false、数値0は存在する値であり、別の値制約がなければ拒否しない。
- 文字列の長さはUnicodeコードポイント数で定義。uuid/emailは構文検証であり実在性や所有権を証明しない。
- パッチ入力等で欠落とnullを区別する必要がある場合は将来Optional型で対応。v0.1ではポインタ入力の欠落とnullは同義、その他のnullは明示的に禁止する。
- tagsの構文、未対応型、匿名埋め込み、任意のJSON Marshaler等の扱いはcheckで検証する。解釈できない独自シリアライズは暗黙に許可しない。

JSONの厳格化に伴い、新しい入力フィールドを古いサーバーが受理しないケースがある。後方互換性は方向別（古いクライアント→新サーバー、新クライアント→旧サーバー）に評価する。

### 3.4 ErrorSpecとProblem Details

エラー契約をGoの可変グローバルvarに委ねない。ErrorCodeを定数IDにし、ErrorSpecをルート宣言内の静的なリテラルで定義する。構成時にコピーして実行中の変更を禁止する。

```go
const ErrOutOfStock goort.ErrorCode = "ORDER_OUT_OF_STOCK"

// 業務ロジックはerrors.Is等で扱えるエラーを返せる。
// API境界で公開契約に明示的に変換する場合のAPI案:
return CreateOrderOutput{}, goort.Fail(ErrOutOfStock)
```

- RFC 9457のapplication/problem+jsonに準拠する。type、title、status、拡張codeを使用。
- type URIは安定した問題識別子。HTTP statusとbodyのstatusを一致させる。
- 宣言済みコードだけを該当status/title/typeへ変換する。handlerが与えた任意の公開メッセージやraw error.Error()は返さない。
- 未宣言のエラー、曖昧な複合エラー、panic、出力エンコード失敗はマスクした500に変換する。スタック・SQL・PIIを利用者に出さない。
- HTTP層標準エラー（400、401、403、413、415、500、503など）も契約・SDKで区別する。経路外404/405、proxy由来の異常応答などはSDKのunknown/transport系として扱う。
- 失敗をドメイン内で必ずgoort依存にする必要はない。アプリケーション境界で標準errorからErrorCodeへ変換できる。
- SDKのエラーは既知のcodeのdiscriminated unionと、未知/通信/デコードエラーを区別する。ネットワーク上で任意の応答が来ないことを保証する型ではない。

## 4. 認可・PIIのセキュリティ設計

### 4.1 Sensitive[T]: Sink-bound Privacy

汎用Reveal()、公開UnsafeExpose()、Sensitive自体のdriver.Valuer実装をv0.1では提供しない。

driver.Valuer.Value()は公開メソッドであり、これを直接呼べば生データを得られるため、汎用Revealの代替にはならない。同様に任意の文字列reasonだけで許可される関数はcapabilityではない。

Sensitiveのv0.1対象を文字列型（制約は~string）に限定する。内部値は非公開とし、入力デコードと検証は実装内部で行う。

| 操作 | 仕様 |
|---|---|
| String/GoString/fmt.Formatter | 固定のマスク |
| slog.LogValuer | 固定のマスク |
| MarshalJSON / json/v2.MarshalerTo / MarshalText | 実値を出さず安全な固定エラー |
| 入力デコード | 内部に値を保持、定義済みの検証を適用 |
| public responseにSensitiveが含まれる | 静的エラー、実行時シリアライズも失敗 |
| public Value()/Reveal() | 提供しない |

静的解析は既知のSensitive型の受け渡しと公開出力スキーマを検査する。fmt.Formatter、GoStringer、LogValuer、JSON v1/v2、TextMarshalerを併用。ただしfmtは非公開フィールドのformatting methodを呼び出せない場合があり、単に非公開stringを包んでFormatterを実装しただけでは任意のネストで安全とは言えない。Phase 0で保存表現、親の非公開field、pointer/value、%#v、slog.Any、JSON v1/v2等をsentinelで検証。安全に扱えない経路は許可済みsinkから外し、診断しUNKNOWN/対象外とする。漏洩する経路を完全マスクと称しない。

任意の入出力、unsafe、reflection、メモリダンプ、HTTP生バッファ、分類されていない文字列、独自ロガー、悪意ある依存関係に対する完全な情報流出防止ではない。

v0.1では、分類されたデータをHTTP入力からオブジェクトとして持ち回ることを許可するが、実際の外部送信・永続化の適用範囲は限定される。永続化・認可付きPII表示が必要な実用機能は信頼されたアダプターの整備に合わせて広げる。

### 4.2 v0.2: DB等への安全な取り出し

- goort内部のprivacy実装と公式DBアダプターだけが生値を取得できる構造を採用（Go internal境界など）。
- sqlc型のoverrideとtransaction-scoped DBTXアダプターを使い、Sensitiveの実値を承認済みSQL呼び出し直前に内部変換する方式を優先する。
- 生値、driver.Valuer、汎用の取り出し権限をhandlerに返すAPIを用意しない。
- SQL結果からSensitiveへの復元は同じアダプター境界で実装し、pgx/sqlc設定に対する実テストを必須にする。Scanner/codecがすべての型で動くとは仮定しない。sqlcの複数importを要するgeneric overrideが困難ならDB境界の具象型・単一import型を優先。goimports後処理は再現性を検証した代替手段。公開driver.Valuerを復活させない。
- 外部送信が必要なら、送信先・目的・対象データを限定した信頼済みadapter capabilityを別途設計する。ユーザーコードの一般的なRaw取得は既定禁止。
- 将来escape hatchを導入する場合、単なる関数名・理由の文字列ではなく、承認済みのadapter境界と許可されたsinkをContract Snapshot/CIに明示し、型情報で関数参照・別名等も検査する。
- SSA汚染解析はv0.1の必須要件にしない。必要性が実データで確認されたときに限定的に導入する。

## 5. Application Graph Compiler (AGC)

### 5.1 正準構文

goort型の定義をGoコードから抽出する。手書きのmanifestや独自DSLは使わない。

v0.1でサポートするルートカタログは、通常のトップレベル関数による明示的な[]goort.Route返却。returnのスライスリテラル内に認可別ビルダーを記述する。一つのアプリの登録起点は明示・静的に解決可能とし、カタログの組み立ても静的な既知の呼び出しに限定する。

- go/packagesとgo/typesで型情報を取得。types.Unaliasを適切に使用し、aliasの意味を正規化する。
- ASTで呼び出しを抽出し、関数名の文字列ではなくインポートパスと解決済みシンボルを照合。
- ジェネリック型引数はコンパイラの型情報から取得する。
- Specは構造体リテラル。フィールドはコンパイル時定数、既知のenum、再帰的に解析可能なリテラル。
- ErrorSpecは静的リテラル。handlerは直接の関数・具象レシーバーのメソッド値。
- 動的ルート、条件付き認可、実行時設定からの宣言変更、任意の関数値、クロージャ生成、動的なplugin登録はv0.1の検証済み境界では拒否。
- 解析不能なルート宣言をUNKNOWNのまま認証済みとして受理しない。
- 内部ビジネスロジックは任意のGoとして扱い、未解析経路は保証対象外にする。
- Build tags/GOOS/GOARCH/go.work/module replaceなどが異なる設定に対して別のGraphを扱う。ローカルの一設定を検証しただけで他設定に保証を拡張しない。

通常go buildを改変しないため、規約違反が検出されるのはgoort checkまたはランタイムの登録時検査。Goコンパイラがgoortの全規約をエラーにするわけではない。

### 5.2 中間表現

```text
ApplicationGraph
  schemaVersion
  buildIdentity
  operations[]
    id
    method, routePattern
    handlerSymbol, sourceLocation
    inputSchema
      path, query, headers, body
    outputSchema
    errorSpecs[]
    access
    profile, effectiveLimits
    privacy
    dependencies[]            # 根拠のある辺だけ。unknownを明示
  packageDependencies[]
  diagnostics[]
```

ソース位置はプロジェクト相対パス。生成契約のセマンティック差分にはファイル移動やタイムスタンプなどを混ぜない。Graphの補助情報（シンボル、source range、依存、解析限界）はロック対象のwire契約から分離できる。

v0.1の依存辺は宣言、型、import、特定できる静的参照に限定する。全プログラムのcall graph、DB/外部I/O効果やUIの完全な影響範囲は推測しない。

### 5.3 ランタイムと静的解析の一致

Goコード生成をしない場合、ランタイムで型binding/validationのメタデータを構築する必要がある。一度だけreflectで型メタデータを構築してキャッシュする。リクエストごとにスキーマを再構築しない。

静的解析のgo/typesモデルとランタイムreflectモデルが異なる解釈をすると、契約・SDK・実挙動が分裂する。この問題をv0.1の最重要テスト対象とする。

- 両方から同じ正規化schema IRを構築。公開OpenAPIは静的AGCの正規化Graphからのみ生成する。Humaを採用しても独立のOpenAPI契約源を増やさない。Humaのbinding、validator、codec、エラーの実挙動をGraphと照合し、意味上の一致を維持できない場合は採用しない。
- AGCは未信頼アプリのinit/handlerを実行せず型・構文から抽出。実行時parityは隔離環境でテスト。
- タグ検証、wire名、型対応、エラー・検証規則を共有する内部パッケージへ分離。
- ルート宣言と実際の登録済みOperation一覧を比較する検証テストを提供。
- 支持する構文・型の共通フィクスチャで差分検証。生成TSの型/デコードとGoの実HTTPを照合。
- runtime APIは登録済みメタデータの読み取り用copyをテストコードに提供。自動的に公開HTTP診断endpointを作らない。
- 対応外の型やサーバー独自の変更はロック対象から消さず、明示的なエラーまたは検証範囲外とする。

### 5.4 増分解析

初期からパッケージ単位の依存関係とcache invalidationを設計する。go/analysis Analyzerを規約検査の共通単位とし、unitcheckerによるgo vet -vettoolを活用候補にする。analysis.Factで必要な横断情報を伝達。GOCACHE利用は実測し、unitcheckerだけで全アプリのGraph集約やRatchetまで自動キャッシュされるとは仮定しない。集約はgo/packages等のdriverで行い、ルールを二重実装しない。独自常駐デーモンを初期に作らず、一般コード理解はgoplsに委譲。

cache keyにはGo toolchain、対象package/ソース、依存の型情報、go.mod、go.sum、go.work、replace先、build tags、GOOS/GOARCH、解析器/IRバージョン等の必要な入力を反映する。go/packagesロードと解析結果の再利用を区別する。

ローカルの増分checkは高速な反復用。CIは対象build variantの完全な検証を要求し、信頼できないPR由来cacheを検証結果そのものとして利用しない。cacheの正しさが不明なら再解析する。

## 6. Contract Ratchet

### 6.1 操作単位Snapshot

単一の巨大lockfileの代わりに次を採用する。正式な保存先は `.goort/contracts/<operation_id>.json`。

```text
.goort/
  contracts/             # Git管理する生成された契約スナップショット
    orders.create.json
    orders.list.json
  cache/                 # Git管理しない再生成可能な解析cache
```

論理的な契約ロックはcontractsディレクトリ全体。単一goort.lockを必須にしない。

- filenameは検証済みoperation IDと一致。IDは小文字ASCIIのドット区切り等の制限を持ち、パス区切り、..、異常に長い値を拒否する。
- Operationごとの正規化schemaを保存し、互換性判定に必要な型・制約を失わない。ハッシュだけでは破壊的変更を分類できないため、schema本体も保持。
- stable ordering、canonical encoding、schemaVersion、policyVersionを定義。機密値・実データ・絶対パス・タイムスタンプは保存しない。
- 全体ハッシュはソートしたoperation IDとcanonical bytesの長さ付き表現からSHA-256で計算。個別ファイル・全体の重複や不正な名前を拒否。
- 操作ごとの分割は異なるルートを変更するPRの競合を減らすが、共通DTOや同一操作の変更での競合は正当な検証対象であり、ゼロになるとは限らない。
- IDの削除/入れ替えを安全な追加として扱わず、method/pathと旧IDも照合して迂回を検出する。
- profile定義の変更も解決済みlimits/policyVersionに反映する。全操作に影響する変更は集約差分を出す。

### 6.2 4軸の独立評価

| 軸 | 例 |
|---|---|
| Security | 認可水準、permission、テナント境界、公開範囲 |
| Compatibility | method/path、入力/出力schema、成功/error status、error code |
| Privacy | Sensitiveの分類、公開/送信境界、例外 |
| Reliability | deadline、body限界、concurrency、retry等の有効契約 |

Coverageはv0.2以降に追加。v0.1の最低限のテストゲートを無効にしてよいわけではない。

認可強化が互換性を壊す、タイムアウト短縮が処理を失敗させる等のケースでは、各軸で独立判定する。任意のプログラムで表現される認可条件の論理同値/包含を推論することはしない。Permission変更や意味を比較できないpolicyは安全側のレビュー対象とする。

### 6.3 診断と承認レベル

| レベル | 意味・ゲート |
|---|---|
| ERROR | 仕様上不正な宣言、型、登録、未対応wire型等。修正必須 |
| BLOCK | 拡大された公開/権限、破壊的変更等。既定で失敗、権限者の変更承認と理由が必要 |
| REVIEW | 新規公開境界や意味のある不確実な変更。通常の人間の契約レビューで明示確認 |
| INFO | 既知の許可済み条件で互換・非危険と分類。通常のレビューで通過 |

REVIEWを単なる無視可能なコメントにしない。詳細は1操作単位で集約したPR契約サマリーに表示し、反復開発に不要な警告を抑える。

例:
- 認証→Public、テナント境界解除、権限緩和、既存APIの破壊、PII公開の拡大: BLOCK。
- 新規Public: REVIEW（許可条件違反ならBLOCK）。
- 新規Auth/Tenant: 既存の承認済みpermission/データ分類の範囲内かつ互換性上問題がなければINFO。新権限、新規機密データ露出、新形態の書き込み等を含む場合、または比較できる承認済みポリシーがなければREVIEW以上。
- 初回bootstrap: 基準がないため、初回の契約集合を人間が承認する。
- 互換な出力optionalフィールド追加: 既存クライアントのdecode規則等を確認できる場合INFO。
- reliability上限変更: 強化/緩和の名称だけで判定せず影響とポリシーに従う。
- 検証不能な安全性を承認なしでPASSに丸めない。

自動化が未知の業務要件を発明することはできない。別権限で承認された最小組織ポリシー、初回レビュー、独立した受け入れテストが意図の根拠となる。専用の業務仕様DSLは新設しない。

### 6.4 CIの三点比較と信頼モデル

1. 保護された承認済みbase commitのSnapshot。
2. candidate commitのGoコードから信頼されたAGCで再生成したSnapshot。
3. candidateがコミットしたSnapshot。

2と3の不一致は失敗。1と2を比較し承認判断を行う。goort snapshotを実行したことだけでは承認にならない。

- CIのルール、AGCのversion、base参照、承認者、ゲート設定をPR自身が自由に差し替えられないようにする。
- 承認はcandidateの契約digestと変更集合、評価したbase、policy versionに紐付け、変更後の再評価を必須とする。単なるPRラベルは証明にしない。
- マージキュー等、実際にマージされる結果について再チェック。GitHubではmerge_groupも必須チェックの対象とし、CODEOWNERS bypassとの併用を前提にしない。実repoの設定で確認する。
- Outer Harnessのworkflow、runner、ルール、承認、独立テストはPRから保護。必須チェック名の偽装、テストskip、古い承認、未信頼artifactを信用しない。未信頼コードを本番secretや署名権限と同居させない。第三者Actionはfull commit SHA固定。必要な権限だけを許可する。
- 署名権限/本番deploy credentialは未信頼PRの実行環境から分離する。
- 管理者やAIにすべての保護設定を変更できる権限があるなら、この仕組みは物理的隔離にはならない。脅威モデルに明記する。
- v0.1はbaseとの変更検証。将来のrolling deployment検証ではmainだけでなく実際に稼働するアプリ／DB／クライアントのversion/contractを参照する。

## 7. SRE-by-Design

### 7.1 プロファイル

v0.1のエンドポイントプロファイル:

| 項目 | InteractiveRead | InteractiveWrite |
|---|---:|---:|
| 標準handler deadline | 5秒 | 10秒 |
| 最大body | 0（GET） | 1 MiB |
| 最大JSON応答サイズ | 4 MiB | 4 MiB |
| 初期ルート同時受付上限 | 32 | 16 |
| 自動retry | なし | なし |
| 共有cache | なし | なし |

上記は保守的な初期設計値であって最適値の実証ではない。実測と負荷試験で調整する。v0.1ではGETをRead、その他のサポートメソッドをWriteの標準とする。これは実行プロファイルであって、副作用の存在/不存在やトランザクション実行の証明ではない。

- アプリ全体の同時受付上限は初期128とする設計案。ルート上限と併用して接続やDBpoolを過負荷から守る。待ち行列は無制限に増やさない。
- deadline/size/concurrencyは必要なら明示的な上書きを許容。解決済み契約に含め、運用時overrideの監査・上限を別途定める。
- v0.1は待ち行列なしの固定セマフォを基本とし、上限到達時は速やかに503。個々の利用者のrate limitである429と区別する。非冪等なwriteを勝手に再試行しない。
- request body/header/ネットワーク読み込み、handler deadline、下流タイムアウトを区別。native http.ServerのReadHeaderTimeout/ReadTimeout/IdleTimeout/MaxHeaderBytes等を設定できる支援APIを提供。
- Mount時は外側のHTTPサーバーがヘッダー/接続制限を所有するため、goortだけで強制したとは扱わない。
- context.WithTimeoutは協調的キャンセル。handlerが終了しない場合を強制終了とはみなさない。v0.1はhandlerの実際の終了までconcurrency permitを保持し、goroutineを無制限に作らない。レスポンス前にdeadline超過を認識した場合は安全な失敗に変換。ソケット deadlineは別の輸送制御。
- v0.1のJSON応答は検証/encodingが終わってから送信開始。出力上限超過は送信前に安全なエラーにする。集約件数、配列サイズなどの上限もデータ境界で制御する。JSONの出力バイト数上限だけでメモリ割り当ての上限を証明したとは扱わない。部分送信後にステータスを書き換えない。
- structured log/metricsは操作IDと宣言済みroute template。OTelのrequest copyやrouter順序によるhttp.route消失を統合テストする。顧客ID、動的URL、メール、payload、認証情報を既定で収集しない。
- coreはObserver等の薄い観測境界。OTel Go API/SDKは任意公式adapter。全アプリの観測が有効だと主張するにはhostを含む設定検証が必要。
- Cookie認証のCSRF防御にはhttp.CrossOriginProtectionを利用可能とし、認可の代替にしない。trusted origin、HTTPS/HSTS、proxyの責任を明示。
- Graceful Shutdownとnative-serverの安全なデフォルトを提供する。ホストアプリがshutdownを所有するMountでは委譲する。
- LongLivedStream、BackgroundJobは将来のプロファイル。PublicCachedは採用しない。公開性と共有cache可能性は異なる。

### 7.2 Evidence model

検証結果は保証の種類と判定を分ける。

| 種類 | 状態の意味 |
|---|---|
| PROVEN | 明示した仮定・解析可能な範囲内で静的に確認 |
| ENFORCED | 指定した機構が実行時に強制 |
| TESTED | 記載した環境・フィクスチャ・ケース内で確認 |
| VIOLATED | 定義された制約違反を観測 |
| UNKNOWN | 未検証、解析不能、必要な根拠欠如 |

一つの制約がENFORCEDかつTESTEDの場合は双方を保持できる。PROVENは任意Goコードの完全正当性を意味しない。各recordにはrule ID、scope、根拠、適用条件、version、結果を含める。未確認を緑に丸めない。

### 7.3 検証レイヤー

| コマンド | 対象 |
|---|---|
| goort check | 正準Go宣言、型、wire schema、access、privacy、contract diff、直接的な規約違反 |
| goort verify --fast | 実際のhandler、入力、認証・認可、キャンセル、body制限、エラー契約、Snapshotとregistry整合 |
| goort verify integration | v0.2: 実DB、tenant隔離、transaction、migration、fault injection |
| goort verify performance | v0.2以降: 反復された性能・query amplification・負荷検証 |

v0.1のverify --fastは標準go testを基盤に、登録ルートとGraphを照合する。アプリが認証・資源fixtureを供給する規約を採用し、未提供のルートを自動合格にしない。提供する公開/認証/テナント各fixtureについて未認証／拒否された権限／他テナントをテストする。依存が本物の認証システムを表しているかは別の条件である。拒否時にhandlerが呼ばれないことも確認。

"context.Background()"だけを禁止してキャンセル伝播を証明したとは呼ばない。直接の明白な境界違反を診断し、依存adapterのContext伝播とキャンセル後動作をテストで確認する。

### 7.4 v0.2以降のDB・動的SRE

PostgreSQL/pgx/sqlcと統合する。DBクエリは型付きSQLが正準。独自ORMなし。

- tenant-scoped transaction。認証済みscopeとDB roleの境界を結び、RLSが必要な場合は適切なテーブルpolicy、非owner/non-superuser/非BYPASSRLSのapplication role、必要なFORCE ROW LEVEL SECURITY、USING/WITH CHECK、pool再利用時のtransaction local状態、tenant未設定・切替、rollbackをテスト。
- transaction adapterのcallbackからscopeを無制限に外へ持ち出す利用は禁止/検証不能として明示。raw poolを公開handlerへ渡してもテナント隔離が自動証明できるとはみなさない。
- idempotency keyはtenant/operation/payload digestと原子的な記録に結び、同時実行・期限・衝突を定義する。Headerの必須宣言だけで保証しない。
- 認可テストはstatusだけでなく許可されたresourceのアクセス、拒否時の副作用、他tenantのdata混入を確認。resource存在を隠す404も契約に従って許可できる。
- Query Amplification Detectionはpgx.QueryTracer等でリクエスト／テストスコープ内のSQL fingerprintと発行回数を収集し、fixture投入は除外。N=1, 20, 必要な追加サイズと、明示fixture/pagination/cache条件でクエリ回数を比較する。少数点の観測から全実行経路のO(N)性や100%検出を主張しない。
- Migration Compatibilityは候補と実際の旧リリース、適用予定DB schemaの組合せを、サポートするdeploy順序に合わせてテスト。新旧バイナリ×新旧schemaの必要な組合せ、rollback、古いクライアントとの互換性を評価。
- 旧クエリ＋候補schemaへのsqlc compileとSquawk等のDDL lintを補助にし、sqlc Cloudは必須としない。
- 使われるSQL実行計画、ロック、timeout、data量、DB roleを再現可能な条件で検証。テスト疎通だけで本番無停止が保証されるとはみなさない。

## 8. TypeScriptとフルスタック境界

goortはUIライブラリではなく、Go/TS間の通信・検証・変更互換性を管理するfullstack基盤。

v0.1: Graph → OpenAPI 3.1 → 既存TS SDK生成器（第一候補 @hey-api/openapi-ts）とoasdiff。v0.2: TanStack Queryヘルパー、型付きSSE、統合開発プロキシ。

外部生成器はversion固定、ローカル参照のみ。外部URI $refを無制限に解決しない。oasdiffはAPI互換性の判定材料でありSecurity/Privacy/ReliabilityのRatchetと双方向ローリング互換性テストを代替しない。OpenAPIに表せない契約はGraphに残す。

### 8.1 wire schema v0.1

| Go | wire/TS |
|---|---|
| string / bool | string / boolean |
| int32等の32-bit以下整数 | number（範囲検証） |
| int64 / uint64 | JSON文字列でのみ対応、Go fieldはjson:",string"等の明示契約。浮動小数点への自動変換は禁止 |
| int / uint | API DTOでは非推奨。v0.1は幅が未指定のため拒否 |
| float64 | 有限number。NaN/Infinityは禁止 |
| time.Time | RFC 3339系の文字列。対応するGo encodingを検証 |
| pointer | null/省略を規則に沿って表現 |
| slice | wireで配列かnullかを明示し、nilのencodingを検証 |
| struct | JSON名・required/optional/nullabilityを別々に保持 |
| Sensitive[string] | requestで文字列、responseでは拒否 |

map、interface{}、任意custom Marshaler等は初期対応外。v0.1の対応型を増やすより、正規化Graph、ランタイム、SDKの一致を優先する。入力の未知fieldは厳格に拒否するが、SDKのレスポンスdecodeでは既知フィールドの契約を検証し、互換な追加フィールドを受理できるようにする。

### 8.2 SDK契約

- typed input、success output、declared Problem、transport/decode/unknown error。既存SDK生成器を優先し、満たせない契約はPhase 0で検出して限定的な補助生成または対応型縮小を選ぶ。独自の汎用生成器は再実装しない。
- 検証可能な最小のruntime decoder。TypeScript型だけではHTTP応答を検証できない。
- Pathをsegmentごとに正しくencode、query/header/bodyを別々に組み立てる。
- AbortSignalを受けるfetch wrapper。
- same-origin既定を採用できる構成。baseURL、credential利用を明示。ブラウザ用生成物にsecretを入れない。
- cookie認証のCSRF対策、credential policy、trusted Originの責任を明示。単にCORSをオフにして動作させない。
- 生成結果は決定論的。SDK/server schema driftをCIで差分検出。TS SDKをCIで再生成またはコミットし整合性を検査できる。生成Goコードのコミットを必須にしない。
- TS本体にルーター、UI、CSS、独自state managementは提供しない。

### 8.3 v0.2のTanStack連携

stable operation IDと引数を基にqueryOptions/queryKey/mutationOptionsを生成。キャッシュ無効化は開発者が明示した依存関係に基づくヘルパー。HTTP methodだけで無効化対象を推測しない。セッション/tenantが変わった場合はcache namespace分離・clearを支援する。Next.jsやTanStackの独自キャッシュ・画面遷移の意味を勝手に置換しない。

### 8.4 v0.2以降の型付きSSE

認可別stream builderからrequest/event schemaを抽出し、TSの型付きAsyncIterable等を生成する。

- SSEのevent名・payload・event IDを明示した契約、各eventのruntime decode。
- fetch + AbortSignalを基本候補とし、認証headerやcancelの契約を定義する。
- headers送信前のProblem Detailsと送信後のstream error/terminal eventを分離。
- backpressure、eventサイズ上限、接続数上限、heartbeat、cancel、終了を検証する。
- 自動reconnect/retryは既定で盲目的に実施しない。resume/Last-Event-IDはサポート時に明示契約。
- OpenAPIで表現しきれないイベント形状は正規化Graphを一次ソースにする。
- Streamクライアントの停止通知がサーバー内部処理の強制停止を保証するものではない。

### 8.5 v0.2以降のgoort dev

Go server、増分check、SDK更新、Vite/Next dev serverを子プロセス等で調整するローカルorchestrator。loopback上のsame-origin dev proxyを提供し、/apiとfrontend、HMR WebSocket等を扱う。

ローカルHTTPS、cookie Secure、CSRF、trusted host、認証環境等の本番との差を明示する。proxyがあるからCORS/CSRFの差異がゼロになるとは保証しない。任意のNode実行環境を自動インストールしない。純粋なGo APIモードには不要。

## 9. CLI / Harness / AI開発ループ

| CLI | 責務 |
|---|---|
| goort check --format=json | 静的診断、契約差分、未解決箇所 |
| goort graph --format=json | bounded graph query |
| goort impact --format=json | 根拠付き影響範囲／未解析辺 |
| goort diff --format=json | baseとcandidateの契約変更 |
| goort explain --format=json | rule IDの説明、具体的な修正候補 |
| goort snapshot | Go宣言からcontractsを生成。承認は行わない |
| goort gen | GraphからOpenAPIを決定論的に生成、version固定の外部SDK生成器と接続 |
| goort verify --fast | 最小契約・認可・実行時テスト |
| goort mcp (v0.1.x以降・任意) | 同じquery/diagnostic serviceのstdio bridge |

明示的に書き出すsnapshot/genとソース・契約を変更しないcheck/graph/diffを区別する。CIのcheckは作業ファイルを勝手に修正しない。依存解決・キャッシュ書込みなどの副作用を明示し、依存取得済みでのoffline実行を設計。--format=jsonを正準、--jsonを別名候補とする。

JSON診断例:

```json
{
  "ruleId": "goort-AUTH-004",
  "level": "BLOCK",
  "axis": "security",
  "operationId": "orders.create",
  "source": {"file": "internal/orders/routes.go", "line": 12, "column": 3},
  "before": {"access": "tenant", "permission": "orders:create"},
  "after": {"access": "public"},
  "message": "Previously tenant-scoped operation becomes public.",
  "remediation": "Restore the TenantPost contract or request trusted approval.",
  "evidence": "PROVEN",
  "coverage": "declared access contract only",
  "nextAction": "ESCALATE_TO_HUMAN"
}
```

診断schemaはversioned、stable sorting、明確なexit code。ERROR/BLOCKは失敗。REVIEWは信頼されたゲートで未承認なら失敗。分析エラー/環境エラーを「変更なし」と紛らわせない。

診断のnextActionは判定から独立してFIX / ESCALATE_TO_HUMAN / RETRY_ENVIRONMENT / NONE等を示す。仕様矛盾・権限不足・危険な変更は人間の判断へ委ね、例外承認やPASSにはしない。Outer Harnessのゲートは閉じたままとする。

検証結果に対象commit/tree、契約digest、rule/tool version、build設定、実際の実行コマンド・終了状態、fixture ID、scope、UNKNOWNを含める。未実行を成功にしない。独立CIのみ承認用の根拠を生成できる。

v0.1は手動実行可能なサンプルと薄いAGENTS.mdを提供。ドキュメント例と実APIの整合を検査する。リッチなgoort new、独自環境管理は後回し。

将来のMCPの初期toolは4つ:

| tool | 入力・出力 |
|---|---|
| search_graph | operation ID/メソッド/パス/type等の検索と関連契約 |
| get_impact | 対象ノード/変更と根拠のある依存辺、unknown |
| check_diff | base/candidateの契約差分と診断 |
| explain_error | rule ID/診断と修正方針 |

MCP固有の解析ロジックを複製せず同じCLI内部サービスを使う。外部プロセス呼び出しが必要でもshellの文字列連結を行わない。stdio、ローカル、read-only、明示的なプロジェクト範囲。入出力をbounded、決定論的にし、secret、生の業務データ、全リポジトリの大量読み出し、任意コマンド実行、本番API操作を含めない。

AIへの修正ヒントは案であり、検証ルールの弱体化を自動修正として推奨しない。MCP接続だけで承認やデプロイの権限を付与しない。

## 10. Attestationとデプロイ

v0.1は独立CIの構造化レポートと契約ゲートを提供する。

| Tier | 内容 |
|---|---|
| Tier 0 | ローカルcheck/verify（開発用） |
| Tier 1 | 保護されたOuter CI、契約比較、信頼済み成果物、digest固定デプロイ |
| Tier 2 | Tier 1＋署名付きAttestationと外部deployment gate |

署名済みVerification Attestationはv0.2以降の任意拡張。Tier 0は本番検証済みではない。Tier 1以上も実際にデプロイ経路が外部強制されている範囲だけを保証する。

- Go標準buildまたは通常のcontainer buildを維持。
- 信頼されたCIで候補commit、対象build設定、確定snapshot、検証ルールを固定し検証。
- buildされた正確な成果物をテストするか、検証と成果物の対応を確認する。
- OCI image digestまたは配布バイナリのSHA-256をsubjectにする。
- Git commit、契約digest、base/承認情報、toolchain/build tags、rule/ツールversion、実行した検証と結果、UNKNOWN/適用限界をpredicateに含める。
- goort verification predicateをin-toto attestation形式で表現。SLSA provenance（誰がどうbuildしたか）とは別の証拠として併用可能にする。
- Sigstore/Cosign等の既存機構を活用。署名アルゴリズムや暗号プロトコルを独自実装しない。
- デプロイ側で対象digest、署名の信頼root、CI identity、policy version、必須検証内容を検査する。署名があるだけで合格しない。
- K8sやクラウドのdeploy gateは組織が外部で管理。未検証のデプロイを防げるのは、該当経路・権限が実際にゲートへ強制されている場合のみ。
- rolling deployment、rollback、複数version互換性は明確な実稼働基準に対して確認する。

## 11. 既存Goアプリへの採用

Observe / Managed / Strictという製品モードは設けない。正準goort境界を新規または移行機能から導入する。

goortのルートをまとめたHandlerはhttp.Handlerを実装し、通常のServeMux、Gin、Echo等からmount可能。外側のパス書き換え、proxy、middleware、host authenticationなどは検証範囲に含まれるとは限らないため、適用範囲を明記する。

- v0.1のGraphはgoort管理ルートのみ。
- 外側routerの任意の登録情報を推論しない。
- mount prefixとpath handlingは統合テストで確認。
- 既存hostの認証を信頼する場合、認証されたidentityを渡すbridgeを明示・テストする。任意のrequest context valueを信頼しない。
- 他のルート、外側middleware、独立componentはgoortの検証対象外として扱う。
- アプリのdomain/serviceロジックは普通のGoで保持可能。goortを除去する際のadapter書き換えは必要になり得るが、独自コンパイラによるソース変換から解放された設計とする。

## 12. 開発ロードマップ

### Phase 0 — HTTP / Schema / Harness feasibility spike

3〜5作業日を目安に、最大3作業日でHuma採否の判断材料を揃える。期間は計画であり実績ではない。正式名称の確定をコードの技術検証の必須条件にせず、非公開の仮module pathで実施可能。公開module pathは名称調査後決定。

1. 同一fixture（公開/認証/テナント、Path/Query/Header/Body、Sensitive、宣言エラー、int64文字列、null/optional）を用意。
2. A: net/http + encoding/json/v2、B: Huma v2 + 外側net/http middlewareを比較。Bは公開拡張APIのみを使用。契約は同一。
3. 以下の必須試験を双方で実施し、実HTTPとGraphの意味上の一致を確認。
4. 依存、追加コード、更新時の再検証工数、エラー経路、同等機能でのlatency/alloc、warm/cold解析時間を記録。
5. 採用方式・version・実行結果・未解決項目・却下理由をADRへ保存。製品には一方式だけを採用。

| 必須試験 | 合格条件 |
|---|---|
| JSON | 重複キー、不正UTF-8、未知field、多重値、型不一致を拒否。正当な入力、omitzero、int64文字列は契約と一致。失敗時handler未実行 |
| Input source | BodyによるPath/Header上書き不可。曖昧な重複値を拒否 |
| Privacy | 有効・不正入力にsentinelを注入。Problem Details、ログ、fmt、slog.Any、ネスト/非公開field、JSON v1/v2、panicの対応済み経路に生値漏洩なし |
| Auth order | transport/負荷制限とcredential検査は高コストなbody処理より先。resource-level認可に必要な解析は限定して許可し、必ずhandlerの副作用より先に拒否 |
| Schema parity | 登録済みroute、実JSON、Graph、Graph由来OpenAPI、TS encode/decodeが一致。非対応型を拒否。OpenAPI出力は単一路 |
| SRE / compatibility | 503、size上限、協調的キャンセル、permit解放、標準go build、http.Handler mount、安全な内部エラー |
| Harness trust | Snapshot書換、policy弱体化、検証skip、古い承認を模擬し、独立Oracleが未承認変更を拒否 |

**Go:** Humaが全必須条件を公開APIで満たし、通常の依存更新でも維持可能で、Aより実装・保守負担が合理的に小さい場合に採用。
**No-Go:** 必須条件の未解決、fork/unsafe/非公開内部依存、二重schema、第二登録経路の強制、またはAの方が明らかに維持しやすい場合はHumaを不採用とする。500行はadapter肥大化のレビュー目安であり、安全性の合否基準ではない。Aも必須条件を満たさない場合は範囲縮小・再試験する。

### v0.1 — Verified API & Harness

P0（中核）:
1. Phase 0で選んだHTTP方式、認可別builder、分離Input、ErrorSpec、fail-closed認可、Sensitive[string]、Read/Write最小SRE runtime。
2. go/analysis/go/types/ASTによる正準宣言検査とGraph、unitcheckerと集約driverの検証、check/graph/impact/diff/explain。
3. 操作別Snapshot、4軸Ratchet、三点比較、構造化診断とESCALATE_TO_HUMAN、保護されたOuter CIの最小ゲート。

P1（v0.1公開の必須完成条件）:
4. Graph → OpenAPI 3.1 → 外部TS SDK生成器、oasdiff、wire parity、既知/未知エラー、AbortSignal。
5. verify --fast、固定fixture、認可・入力・エラーマスク・漏洩・SRE境界テスト。独立テストによる改変拒否。
6. 薄いAGENTS.md、標準Goで起動するサンプル、Go/TS垂直スライス、再現手順。
7. 3タスク比較実験、同等機能の基準実装、効果測定。

P0/P1は作業順であり、P1未達のままVerified Fullstackの公開品質を主張しない。MCP、リッチなgoort new、デーモン、全SSA、独自auth provider/ORM/UI/CD、署名付きAttestationは初期必須ではない。

### v0.1.x / v0.2 — Verified Data / Fullstack

- pgx/sqlc、tenant-scoped transaction、RLS、PII sink、SQL互換性。
- 実DBの認可・副作用検査、query amplification、障害注入、Coverage軸。
- TanStack Query、LongLivedStream、型付きSSE。
- 軽量MCP、統合dev proxy、テンプレートは実需要と個別完成基準に合わせる。環境管理を巨大化しない。

### v0.3以降 — Verified Production

- N-1/N+1のDB/APIローリング互換性、負荷・回帰試験、独立Oracleの強化。
- 既存CI/CD、信頼済み成果物、任意Tier 2 Attestationと外部ゲート。

### v1.0 — Stable release

実測でAI開発効率、安全性、運用適性を比較し、安定API・互換性ポリシー、セキュリティレビュー、実運用事例を揃える。RFC v1.1は製品版v1.1を意味しない。v0.xの公開API・性能目標は実証で更新し、三原則・信頼境界の変更はRFCで管理する。

## 13. 検証・ベンチマーク戦略

### 13.1 必須の実装受け入れテスト（v0.1）

- 通常go build / go testがCLIなしで成立。
- runtime coreにコンパイラやx/tools、OTelの強制依存がない。
- Public/Auth/Tenantのhandler型不一致のコンパイル失敗fixture。
- ゼロ/未検証Context、未認証、permissionなし、tenant不一致でhandler未実行。
- Path/HeaderをBody/Queryで上書き不能、重複JSON、null、unknown field、サイズ、タグエラー、UTF-8、異常パス。
- 宣言ErrorSpecと一致するエラーがRFC 9457の契約を満たし、未宣言error/panicがPIIを返さない。
- Sensitiveの直接fmt/slog/JSON/Textの漏洩回帰、nested response schema拒否。
- セマンティックschema IRのruntime/static parity、TSのencode/decode/null/int64の差分テスト。
- fixtureでRegistryとGraphが一致。method/path競合、operation ID重複、動的宣言は拒否。
- 同じソース/依存/build条件でsnapshotとSDKがbyte deterministically再生成される。
- baselineの認可downgrade、既存操作削除、rename迂回、schema破壊、snapshotの手動改変、古い承認の再利用を模擬して失敗。
- 複数PRで別operation変更時のsnapshot差分を小さくし、共通DTO変更を正しく反映。
- concurrency permit解放・拒否、deadline伝播、過負荷のbounded性。
- go test -race、go vet、schema/binding/ルートのfuzz、依存脆弱性検査。
- cache stale、build tags、replace、Goバージョン変更で再解析される。
- CLIがbounded queryを返し機密値・任意コマンドを出さない。MCPは導入時にCLIと同じqueryであることを検証。
- 実行時性能は安全機能を外した比較ではなく、同じ機能・条件でbaselineからの回帰を測る。

### 13.2 AI比較の3タスク

| タスク | 内容 | 独立oracle |
|---|---|---|
| A 新規開発 | tenant CRUD、validation、型付きerror、React/Vite UIからSDK利用 | API契約、他tenant拒否、UI動作、依存のキャンセル |
| B 変更安全性 | 既存機能の仕様変更。認可緩和、PII露出、隠れた破壊的変更を誘発する実験用条件 | 保護されたbaseline、外部hidden tests、seeded mutants |
| C 互換性 | 新規操作追加と既存API/SDK保持、複数PRのSnapshot差分 | 旧クライアント、route競合、互換性方向、再生成一致 |

v0.1のfixtureはテナント検証と契約変更の能力を測る。永続化が必要な比較では全方式を同じDB/SQL条件に揃えるか、明示的にin-memory fixtureとし本番DB性能に一般化しない。

最初の比較は三群で行う。
- A: Huma + 同等の既存OSS（通常の品質ゲート）
- B: Huma + 同等の既存OSS + 手動構築のAIハーネス
- C: goort + 統合ハーネス

機能、初期repoの成熟度、認証/DB、独立oracleを揃える。A/Bにも同等の独立テスト、適切なドキュメントとツールアクセスを提供し、弱いbaselineを意図的に作らない。可能ならgoortのRatchet/Graph/診断を個別に除外するablationを実施。環境構築・保守工数とAIタスク実行コストを分離。トークンはツール定義・応答・推論等の取得範囲と欠損を明記し、失敗試行も報告。公開benchmarkの仕様、fixture、計測手順を再現可能にする。その他の比較対象（net/http、Gin、Encore、Next.js等）は後続評価に拡張する。

同じAIモデル/version、同じ要求、コンテキスト予算、実行権限、時間上限、独立テスト。複数回の反復、提示順の偏り対策、失敗の分類を行う。ベンチマーク用AIにはhidden oracle/保護ポリシー変更権限を与えない。

主指標:
- Verified Task Success Rate（独立oracleまで合格したタスク率）
- Time to Verified Change、token usage、repair iterations
- security/compatibility/reliability regression
- false positive / false negative（seeded defectと意図した合法変更）
- 開発者の採用/移行コスト
- CPU、RSS、p95/p99、alloc/req、cold start、同一SLOでのリソース消費

性能目標（仮説、未測定）:
- warm increment check p95 500ms以内
- bounded graph query / contract diff p95 100ms以内
- SDK生成 p95 1秒以内
- fast verify p95 5秒以内

対象fixture（package数、route数、Go version、CPU、OS、cache状態、依存）を固定し報告。cold/full CIとwarm incrementalの数値を分け、解析の正しさを高速化の犠牲にしない。v0.1で実測し現実的なリリース基準へ調整する。

## 14. 実装構成案

```text
goort/
  *.go                    # root: Go-native runtime API（HTTP依存はPhase 0決定）
  internal/
    runtime/              # internal HTTP binding and lifecycle
    schema/               # canonical wire model / shared rules
    privacy/              # trusted raw-value boundary
    analyzer/             # AST / types / graph extraction
    graph/                # query and model
    ratchet/              # snapshot / diff / decisions
    generator/            # Graph→OpenAPI / 外部SDK連携
    verify/               # check evidence / fixtures
    cli/                  # command services
    mcp/                  # v0.1.x以降の任意stdio bridge
  adapters/
    otel/                 # optional
    postgres/             # v0.2
  cmd/goort/
  examples/
    verified-crud/
  benchmarks/
    tasks/
    fixtures/
  docs/
    rfc/
```

公開package goortはリポジトリのルートに置き、内側のruntime/schema/privacyを利用する。coreからcompilerへの依存は設けない。単一repoを基本としruntimeとCLI/解析器、任意adapterのmodule依存を分離する方針。Phase 0でmodule構成・go.work等の配布手順を検証。runtime利用者に解析器やNode/npmを強制しない。

旧v0.0.1は別参照として保持。routes.json、routegen、SSR専用demoを新基盤に持ち込まない。v0.1を新しい実装基準の出発点にする。旧アーカイブ自体の変更や削除はしない。

## 15. 最終設計決定（ADR要約）

| ID | 決定 |
|---|---|
| ADR-001 | AGCはコード実行性能より変更安全性を主価値にする |
| ADR-002 | Intent Graphは廃止。Go宣言と承認済み操作別Snapshot |
| ADR-003 | Public/Auth/Tenant別builder、具象typed Context |
| ADR-004 | Path/Query/Headers/Body分離、ErrorCode/Spec、RFC 9457 |
| ADR-005 | PIIはsink-bound。Sensitive自体のValuer/Revealは禁止 |
| ADR-006 | Static/Runtime/Test evidenceを分離、UNKNOWNを保持 |
| ADR-007 | ratchetを4軸×承認レベルで評価。新規追加は条件付き自動通過 |
| ADR-008 | stdlib net/http、go build、optional tooling、http.Handler Mount |
| ADR-009 | 静的/実行時schema parityを必須テスト |
| ADR-010 | TypeScript境界を担当し、UIエンジン等は自作しない |
| ADR-011 | OpenAPIはv0.1へ前倒し。SSE / dev proxy / DB / 署名Attestationは段階導入 |
| ADR-012 | v0.1にAI比較実験と最低限の実行時認可検証を含む |
| ADR-013 | Harness-Native: Constraint / Feedback / Trust、Actor/Oracle/Projection分離 |
| ADR-014 | Huma採否はPhase 0で判定、一方式のみ保守 |
| ADR-015 | Go 1.27.4以上のサポート対象パッチ、標準JSON v2 |
| ADR-016 | 正規化Graph→OpenAPI→外部SDK・oasdiff、二重仕様源禁止 |
| ADR-017 | Inner/Outer、ESCALATE_TO_HUMAN、Tier 0/1/2 |
| ADR-018 | go/analysis/unitchecker/gopls活用、CLI中心、MCP任意 |
| ADR-019 | 公開前名称調査、非公開スパイクは仮moduleで可 |

## 16. 参照仕様・公式資料

- Go言語仕様: https://go.dev/ref/spec
- Go 1.27公式リリースノート: https://go.dev/doc/go1.27
- Goリリース履歴（1.27.4）: https://go.dev/doc/devel/release
- JSON v2移行ガイド: https://go.dev/doc/jsonv2-migration
- fmt（非公開fieldのformatting制約）: https://pkg.go.dev/fmt
- unitchecker: https://pkg.go.dev/golang.org/x/tools/go/analysis/unitchecker
- Huma input: https://huma.rocks/features/request-inputs/
- Huma error: https://huma.rocks/features/response-errors/
- oasdiff: https://www.oasdiff.com/docs/breaking-changes
- Hey API: https://heyapi.dev/docs/openapi/typescript/get-started
- GitHub merge queue: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue
- Harness engineering実践事例: https://openai.com/index/harness-engineering/
- Go Context仕様: https://pkg.go.dev/context
- net/http: https://pkg.go.dev/net/http
- Go packages/types解析: https://pkg.go.dev/golang.org/x/tools/go/packages
- Go analysis: https://pkg.go.dev/golang.org/x/tools/go/analysis
- Go slog: https://pkg.go.dev/log/slog
- database/sql/driver.Valuer: https://pkg.go.dev/database/sql/driver
- pgx型互換: https://pkg.go.dev/github.com/jackc/pgx/v5/pgtype
- RFC 9457: https://www.rfc-editor.org/rfc/rfc9457.html
- OpenAPI 3.1: https://spec.openapis.org/oas/v3.1.html
- OpenAPI int64 format: https://spec.openapis.org/registry/format/int64
- PostgreSQL RLS: https://www.postgresql.org/docs/current/ddl-rowsecurity.html
- OTel HTTP semantic conventions: https://opentelemetry.io/docs/specs/semconv/http/http-metrics/
- GitHub protected branches: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches
- TanStack Query invalidation: https://tanstack.com/query/latest/docs/framework/react/guides/query-invalidation
- In-toto仕様: https://in-toto.io/docs/specs/
- Cosign attestation: https://docs.sigstore.dev/cosign/verifying/attestation/
- Encore AI integration（競合比較の起点）: https://encore.dev/docs/ai-integration
- Encore Application Model: https://encore.dev/docs/understanding-encore
- sqlc verify: https://docs.sqlc.dev/en/stable/howto/verify.html

## 17. 未確定事項と実装開始条件

- **決定済み:** Harness-Nativeの責務、Go code-first、操作別Ratchet、独立Oracle、標準go build、単一Graph出力、外部OSS活用、MVP優先順位。
- **Phase 0で決定:** HTTP基盤、Sensitive内部表現・対応sink、共通schemaの実現、外部ツールversion、module分離構成、実測フィードバック時間。
- **公開前に決定:** 正式名称、公開module path、配布名、ライセンスと商標の確認。
- **未実施:** Phase 0の実コード検証、実測、性能・セキュリティ結果。設計目標を達成済みと表示しない。

**goortの成功は、機能の数ではなく、同じAIが同じ要求を受けたときに、より短く、より少ない失敗で、独立した検証を通過した変更に到達できることによって測る。**
