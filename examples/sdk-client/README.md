# GOort TypeScript SDK example

The Go API in [main.go](main.go) supplies the route declarations. The generated client uses Fetch and Valibot to validate supported request and response data. For an interactive React example that already contains generated clients, see the [fullstack task app](../fullstack/README.md).

## Generate and typecheck the SDK

Use Go 1.27.4 or newer and the [Node and npm versions used in verification](../fullstack/README.md#prerequisites). From a clean checkout, run these commands from the repository root. The generator is installed outside the analyzed examples. The client installs its own Valibot dependency for typechecking.

```sh
sdk_work=$(mktemp -d)
export GOORT_SDKGEN_DIR="$sdk_work/sdkgen"
cp -R tools/sdkgen "$GOORT_SDKGEN_DIR"
(cd "$GOORT_SDKGEN_DIR" && npm ci --ignore-scripts)
(cd examples/sdk-client && npm install --ignore-scripts --no-package-lock)
export GOWORK=off
(cd tools && go build -mod=readonly -o "$sdk_work/goort" ./cmd/goort)
"$sdk_work/goort" gen sdk --dir=examples/sdk-client --out=examples/sdk-client/generated
"$GOORT_SDKGEN_DIR/node_modules/.bin/tsc" -p examples/sdk-client/tsconfig.json
```

From the same shell, check the generated files without rewriting them:

```sh
"$sdk_work/goort" gen sdk --check --dir=examples/sdk-client --out=examples/sdk-client/generated --format=json
```
