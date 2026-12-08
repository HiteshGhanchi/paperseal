#!/usr/bin/env bash
# Registers every PaperSeal user with its organisation's Fabric CA, embedding
# the role and pid attributes in the enrollment certificate (":ecert"), and
# writes the identity + connection profile the backend uses into
# network/identities/<user>/.
set -euo pipefail
source "$(dirname "$0")/env.sh"
need_samples
OUT="$REPO/network/identities"
mkdir -p "$OUT"

# user role org
USERS=(
  "board1 board 1" "custodian1 custodian 1" "custodian2 custodian 2" "custodian3 custodian 2"
  "courier1 courier 1" "centre1 centre 1" "centre2 centre 1" "centre3 centre 1" "investigator1 investigator 2"
)

for entry in "${USERS[@]}"; do
  read -r user role org <<<"$entry"
  if [[ $org == 1 ]]; then port=7054; peer=7051; else port=8054; peer=9051; fi
  orgdir="$TN/organizations/peerOrganizations/org${org}.example.com"
  tlsca="$TN/organizations/fabric-ca/org${org}/ca-cert.pem"
  export FABRIC_CA_CLIENT_HOME="$orgdir"
  echo "-- $user ($role, Org${org}MSP)"
  if ! out=$(fabric-ca-client register --caname "ca-org${org}" --id.name "$user" --id.secret "${user}pw" --id.type client \
      --id.attrs "role=${role}:ecert,pid=${user}:ecert" --tls.certfiles "$tlsca" 2>&1); then
    if grep -qi "already registered" <<<"$out"; then
      echo "   (already registered)"
    else
      echo "$out" >&2; exit 1
    fi
  fi
  msp="$orgdir/users/${user}@org${org}.example.com/msp"
  rm -rf "$msp"
  fabric-ca-client enroll -u "https://${user}:${user}pw@localhost:${port}" --caname "ca-org${org}" \
    -M "$msp" --tls.certfiles "$tlsca" >/dev/null
  mkdir -p "$OUT/$user"
  cp "$msp/signcerts/cert.pem" "$OUT/$user/cert.pem"
  cp "$msp"/keystore/*_sk "$OUT/$user/key.pem"
  cat > "$OUT/$user/connection.json" <<JSON
{
  "mspId": "Org${org}MSP",
  "peerEndpoint": "localhost:${peer}",
  "peerHostOverride": "peer0.org${org}.example.com",
  "tlsCACertPath": "$orgdir/peers/peer0.org${org}.example.com/tls/ca.crt"
}
JSON
done
echo "Identities written to $OUT"
