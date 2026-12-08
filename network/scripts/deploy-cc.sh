#!/usr/bin/env bash
# Packages, installs, approves and commits the PaperSeal chaincode. The
# endorsement policy requires BOTH organisations, so neither org alone can
# forge a time-lock decision. Bump V/SEQ to upgrade: V=1.1 SEQ=2 make fabric-deploy
set -euo pipefail
source "$(dirname "$0")/env.sh"
need_samples
trap 'rm -rf "$REPO/chaincode/vendor"' EXIT
cd "$TN"
./network.sh deployCC -c "$CHANNEL" -ccn "$CC_NAME" -ccp "$REPO/chaincode" -ccl go \
  -ccv "${V:-1.0}" -ccs "${SEQ:-1}" -ccep "AND('Org1MSP.peer','Org2MSP.peer')"
