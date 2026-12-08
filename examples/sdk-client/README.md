# GOort TypeScript SDK example

This example pairs a Go API server in `main.go` with a generated TypeScript Fetch SDK.

## Generate and typecheck the SDK

From the repository root, install the pinned generator toolchain in `/tmp/goort-p1a4-tools` (keeping the repository tree symlink-free), install `valibot@1.6.0` in `examples/sdk-client`, build `goort`, and generate the SDK into `examples/sdk-client/generated`:

```sh
mkdir -p /tmp/goort-p1a4-tools
cp tools/sdkgen/package.json tools/sdkgen/package-lock.json tools/sdkgen/config.json tools/sdkgen/generate.mjs /tmp/goort-p1a4-tools/
(cd /tmp/goort-p1a4-tools && npm ci --ignore-scripts)
(cd tools && GOWORK=off go build -o ../bin/goort ./cmd/goort)
./bin/goort gen sdk --dir=./examples/sdk-client --out=./examples/sdk-client/generated
/tmp/goort-p1a4-tools/node_modules/.bin/tsc -p examples/sdk-client/tsconfig.json
```

To check for drift without writing files:

```sh
./bin/goort gen sdk --check --dir=./examples/sdk-client --out=./examples/sdk-client/generated --format=json
```
