#!/usr/bin/env bash
# Starts the Fabric test network (2 orgs + orderer, with Fabric CAs) and creates the channel.
set -euo pipefail
source "$(dirname "$0")/env.sh"
need_samples
cd "$TN"
./network.sh up createChannel -c "$CHANNEL" -ca
