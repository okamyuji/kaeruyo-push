#!/bin/sh
# Lambda（provided.al2023、arm64）用の bootstrap を infra/build に作る。terraform apply の前に実行する。
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root/backend"
# lambda.norpc はカスタムランタイムで使わない RPC モードを外し、バイナリを小さくする。
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags lambda.norpc -trimpath -ldflags='-s -w' -o "$root/infra/build/bootstrap" ./cmd/lambda
echo "built infra/build/bootstrap"
