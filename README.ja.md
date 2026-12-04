# GOort

GoのためのHarness-Nativeフルスタックフレームワーク。

Build with AI. Ship with evidence.

[English](README.md)

GOortは、人間とAIが同じGoのルート宣言をもとに、Webアプリケーションの契約と変更を検証できるようにする開発初期のフレームワークだ。現在の実装はHTTPランタイムを対象とする **v0.1-P0b（Security & Reliability）** で、フルスタック向けのツールチェーンは計画段階にある。

- **AI-Native** — 型付き宣言を共通の仕様源とし、構造化されたフィードバックと独立した変更検証を設計に組み込む。
- **SRE-by-Design** — プロファイルに応じた期限・サイズ・同時実行数の制限をランタイムに適用し、検証手順と結果を記録する。
- **Go-Native** — コアは `net/http`、`encoding/json/v2`、標準の `http.Handler` を使い、外部Goモジュール依存を持たない。

## ローカルで試す

Go **1.27.4以降**を使う。取得先は `ShumaKitayama/goort` で、[`go.mod`](go.mod) のモジュール宣言とGoコードのimportは `github.com/goort-dev/goort` だ。[英語READMEのサンプル手順](README.md#run-a-local-example)では、チェックアウトと `replace` を使って `/health` を起動する。

## P0bの実装範囲

- 公開・認証付き・テナント単位の型付きルートと、アプリケーションが提供する認証・認可インターフェース。
- `Path`、`Query`、`Headers`、`Body` を分けた入力、厳格なJSON検証、RFC 9457 Problem Details。`tools` モジュールで静的抽出と実行時スキーマの一致をテストする。
- リクエスト単位の認可コンテキスト、`http.CrossOriginProtection` によるクロスオリジン検査、対応する出力経路での偶発的露出を抑える `Sensitive[string]`。
- アプリ全体とプロファイルの二層同時実行制限、入出力サイズ制限、協調的キャンセル。OpenTelemetryは独立した任意のアダプターとして利用できる。

Application Graph Compiler、Contract Ratchet、OpenAPI・TypeScript生成、DB連携は今後の計画だ。[アーキテクチャとロードマップ（英語）](docs/architecture.md)と[RFC](docs/rfc/goort-RFC-v1.1.md)を参照。

## 検証と貢献

リポジトリのルートから `./scripts/verify_p0b.sh` を実行する。個別の検証コマンドは[貢献ガイド](CONTRIBUTING.md)、計測条件と記録済みの結果は[ADR-022](docs/adr/ADR-022-p0b-security-and-reliability.md)、脆弱性の報告方法と保護の範囲は[セキュリティポリシー](SECURITY.md)を参照。

## ライセンス

現時点で、このリポジトリのプロジェクトライセンスは公開されていない。
