#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
toolchain="$1/toolchains/llvm/prebuilt/linux-x86_64/bin"
export GOWORK=off
go version
git rev-parse HEAD

build() {
  local arch=$1 abi=$2 triple=$3
  local dest="android/generated-native/$abi/libagentfactory.so"
  mkdir -p "$(dirname "$dest")"
  # Despite the APK packaging suffix, this is an Android process executable (PIE), not a JNI library.
  GOOS=android GOARCH="$arch" CGO_ENABLED=1 CC="$toolchain/${triple}29-clang" go build -mod=readonly -tags=sqlite_omit_load_extension \
    -trimpath -buildmode=pie -ldflags='-s -w -linkmode=external -extldflags=-Wl,-z,max-page-size=16384' \
    -o "$dest" .
  "$toolchain/llvm-readelf" --file-header --program-headers "$dest"
  "$toolchain/llvm-readelf" --program-headers "$dest" | grep 'Requesting program interpreter: /system/bin/linker64'
  sha256sum "$dest"
}
build amd64 x86_64 x86_64-linux-android
build arm64 arm64-v8a aarch64-linux-android
