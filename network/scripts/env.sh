#!/usr/bin/env bash
# Shared settings for the PaperSeal Fabric scripts.
REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export FABRIC_SAMPLES="${FABRIC_SAMPLES:-$HOME/fabric-samples}"
export FABRIC_VERSION="${FABRIC_VERSION:-2.5.16}"
export CA_VERSION="${CA_VERSION:-1.5.23}"
export PATH="$FABRIC_SAMPLES/bin:$PATH"
export FABRIC_CFG_PATH="$FABRIC_SAMPLES/config"
export GOTOOLCHAIN=local
TN="$FABRIC_SAMPLES/test-network"
CHANNEL="${CHANNEL:-mychannel}"
CC_NAME="${CC_NAME:-paperseal}"

need_samples() {
  if [[ ! -x "$TN/network.sh" ]]; then
    echo "fabric-samples not found at $FABRIC_SAMPLES. Run: make fabric-install" >&2
    exit 1
  fi
}
