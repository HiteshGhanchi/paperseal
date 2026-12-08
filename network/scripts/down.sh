#!/usr/bin/env bash
# Tears down the Fabric test network and removes generated identities.
set -euo pipefail
source "$(dirname "$0")/env.sh"
need_samples
cd "$TN"
./network.sh down
rm -rf "$REPO/network/identities"
