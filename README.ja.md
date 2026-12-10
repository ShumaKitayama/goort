# GOort

GoのためのHarness-Nativeフルスタックフレームワーク。

Build with AI. Ship with evidence.

[English](README.md)

GOortは、型付きのGoルート宣言からHTTP APIを組み立て、その宣言をもとに契約の差分確認、OpenAPI・TypeScript SDKの生成、変更の検証を行うフレームワークだ。`main` の開発マイルストーンは **v0.1-P1b-2a**。GoとReactを組み合わせたタスク管理アプリを試せる。

## 使い始める

- **Goだけで試す。** Go 1.27.4以降で[最小の `/health` サンプル](README.md#run-a-local-example)を起動できる。モジュールとimportのパスは `github.com/ShumaKitayama/goort`。
- **ブラウザーで操作する。** [フルスタック例](examples/fullstack/README.md)では、React画面から公開・認証付き・テナント単位のAPIを呼び出せる。BearerとCookieの2構成があり、認証情報とデータはローカル検証用だ。
- **クライアントを生成する。** [TypeScript SDK例](examples/sdk-client/README.md)に生成と型チェックの手順がある。

## 実装済みの機能

| 領域 | できること |
| --- | --- |
| HTTPランタイム | `Public*`、`Auth*`、`Tenant*` の型付きルート、厳格なJSON入力検証、RFC 9457エラー、期限・サイズ・同時実行数の制限。コアは標準の `http.Handler` として使え、OpenTelemetryは任意の別モジュール。 |
| 契約検証 | Application Graph Compiler（AGC）がGoの宣言を解析し、操作単位のSnapshotを作る。Semantic DiffとContract Ratchetで契約変更をポリシーに照らして確認できる。 |
| OpenAPI・SDK | OpenAPI 3.1.1の生成と互換性チェック、FetchベースのTypeScript SDK生成、Valibotによる実行時検証。 |
| 統合検証 | `goort verify --fast` は増分解析で変更中の確認に使う。`--full` は新規解析、Snapshotチェック、Goのbuild・vet・test、設定済みの検証を実行する。どちらもローカルのTrust Tier 0だ。 |

[アーキテクチャとロードマップ](docs/architecture.md)に、現在の構成と今後のDB連携などの計画をまとめている。

## 検証と貢献

[CLIリファレンス](docs/cli/reference.md)にビルド方法とコマンド一覧、[貢献ガイド](CONTRIBUTING.md#verify-your-change)に変更内容に応じた検証手順がある。結果を報告するときは、実行したコマンドと各チェックの結果を添える。脆弱性の報告方法は[セキュリティポリシー](SECURITY.md)を参照。

## ライセンス

[MIT License](LICENSE)。
