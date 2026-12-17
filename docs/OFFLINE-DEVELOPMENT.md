# Offline development environment

The Offline Go development environment workflow exports the actual CI-selected
Go toolchain, exact source commit and vendored module dependencies. It verifies
the module cache and builds/tests the exported source with network resolution
disabled before publishing. No private media, model weights, API tokens or
.git credentials are included. Artifacts are repository-scoped.

Download the manifest and every numbered part of both bundles from the same
workflow run. Extract the ZIP wrappers into one directory, then execute:

    sha256sum -c parts.sha256
    cat toolchain.part-* > toolchain.tar.gz
    cat source-vendor.part-* > source-vendor.tar.gz
    sha256sum -c archives.sha256
    mkdir -p go src
    tar -xzf toolchain.tar.gz -C go
    tar -xzf source-vendor.tar.gz -C src
    export PATH="$(pwd)/go/bin:$PATH"
    export GOTOOLCHAIN=local GOWORK=off CGO_ENABLED=0
    export GOPROXY=off GOSUMDB=off GOFLAGS=-mod=vendor
    go version
    cd src
    sha256sum -c ../modules.sha256
    git init -q
    git add -f -- . ':!vendor'
    bash tools/dev/preflight.sh

The local repository is a worktree snapshot; commit.txt records its upstream
base. Do not publish its vendor directory. Re-export when go.mod/go.sum changes.
For later source-only revisions, synchronize the exact upstream source or
changed files into this local worktree and use the existing toolchain/vendor
if module hashes still agree. CI remains the final independent regression gate.
