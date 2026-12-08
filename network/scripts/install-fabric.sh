#!/usr/bin/env bash
# Downloads Hyperledger Fabric 2.5 binaries, Docker images and fabric-samples
# using the official Hyperledger install script. (~1.5 GB of Docker images.)
set -euo pipefail
source "$(dirname "$0")/env.sh"
cd "$HOME"
curl -fsSLo install-fabric.sh https://raw.githubusercontent.com/hyperledger/fabric/main/scripts/install-fabric.sh
chmod +x install-fabric.sh
./install-fabric.sh --fabric-version "$FABRIC_VERSION" --ca-version "$CA_VERSION" docker samples binary
echo "Fabric installed in $FABRIC_SAMPLES"
