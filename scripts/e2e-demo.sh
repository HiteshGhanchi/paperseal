#!/usr/bin/env bash
# PaperSeal end-to-end demo. Runs the full story against a running backend:
# seal -> custody -> early release rejected -> release after start -> centre
# decrypts -> full and partial leak traced back to the centre -> audit.
# Works in both dev mode (uses the demo clock) and fabric mode (waits).
set -euo pipefail

API="${API:-http://localhost:8080/api}"
DIR="$(cd "$(dirname "$0")" && pwd)"
OUT="$DIR/out"; mkdir -p "$OUT"
PASS=0

c_green=$'\e[32m'; c_red=$'\e[31m'; c_bold=$'\e[1m'; c_dim=$'\e[2m'; c_off=$'\e[0m'
step() { echo; echo "${c_bold}== $*${c_off}"; }
pass() { PASS=$((PASS+1)); echo "  ${c_green}PASS${c_off} $*"; }
die()  { echo "  ${c_red}FAIL${c_off} $*"; exit 1; }

# req USER METHOD PATH [JSON]  -> sets $STATUS and $BODY
req() {
  local user=$1 method=$2 path=$3 data=${4:-}
  local auth=()
  [[ -n $user ]] && auth=(-H "Authorization: Bearer ${TOK[$user]}")
  local resp
  resp=$(curl -sS -w $'\n%{http_code}' -X "$method" "$API$path" -H 'Content-Type: application/json' "${auth[@]}" ${data:+--data "$data"})
  STATUS=${resp##*$'\n'}; BODY=${resp%$'\n'*}
}
assert_status() { [[ $STATUS == "$1" ]] && pass "$2 (HTTP $STATUS)" || die "$2: want HTTP $1, got $STATUS: $BODY"; }
assert_eq() { [[ $1 == "$2" ]] && pass "$3 = $1" || die "$3: want '$2', got '$1'"; }

step "Backend health"
req "" GET /health; assert_status 200 "backend reachable"
MODE=$(jq -r .mode <<<"$BODY"); echo "  ledger mode: ${c_bold}$MODE${c_off}"

step "Log in demo users"
declare -A TOK
for u in board1 custodian1 custodian2 custodian3 courier1 centre1 centre2 centre3 investigator1; do
  req "" POST /auth/login "{\"username\":\"$u\",\"password\":\"paperseal\"}"
  [[ $STATUS == 200 ]] || die "login $u: $BODY"
  TOK[$u]=$(jq -r .token <<<"$BODY")
done
pass "9 users logged in"

EXAM="EXAM-$(date +%s)"
if [[ $MODE == dev ]]; then LEAD=3600; else LEAD=${FABRIC_LEAD:-90}; fi
LEDGER_NOW=$(curl -s "$API/health" | jq -r .ledgerTime)
START=$(date -u -d "$LEDGER_NOW + $LEAD seconds" +%Y-%m-%dT%H:%M:%SZ)

step "Board creates $EXAM (k=2 of n=3 custodians, 3 centres, starts $START)"
req board1 POST /exams "{\"examId\":\"$EXAM\",\"title\":\"Physics Paper I\",\"startTime\":\"$START\",\"k\":2,
  \"custodians\":[\"custodian1\",\"custodian2\",\"custodian3\"],\"centres\":[\"centre1\",\"centre2\",\"centre3\"]}"
assert_status 201 "exam created on ledger"

step "Board uploads the paper: encrypt, split key, commit variants (one SealExam tx)"
req board1 POST "/exams/$EXAM/paper" "$(cat "$DIR/data/paper.json")"
assert_status 200 "paper sealed"
assert_eq "$(jq -r .exam.status <<<"$BODY")" SEALED "exam status"
jq -r '.variants[] | "    \(.centreId)  fingerprint=\(.fingerprintHash[0:16])...  ciphertext=\(.ciphertextHash[0:16])..."' <<<"$BODY"

step "Chain of custody: board1 -> courier1 -> centre (centre1 arrives with a different seal)"
for c in centre1 centre2 centre3; do
  req board1 POST "/exams/$EXAM/custody/$c/handover" "{\"to\":\"courier1\",\"location\":\"Govt Press, Mumbai\",\"sealNo\":\"SEAL-$c\"}"
  assert_status 200 "board1 -> courier1 for $c"
  seal="SEAL-$c"; [[ $c == centre1 ]] && seal="SEAL-REPLACED"
  req courier1 POST "/exams/$EXAM/custody/$c/handover" "{\"to\":\"$c\",\"location\":\"$c strongroom\",\"sealNo\":\"$seal\"}"
  assert_status 200 "courier1 -> $c"
done
req investigator1 GET "/exams/$EXAM/custody/centre1"
assert_eq "$(jq -r '.events[-1].sealMismatch' <<<"$BODY")" true "centre1 seal mismatch flagged"

step "Insider tries to open the paper early"
req custodian1 POST "/exams/$EXAM/release" '{"password":"paperseal"}'
assert_status 423 "early release blocked by chaincode time-lock"
assert_eq "$(jq -r .outcome <<<"$BODY")" REJECTED_TIMELOCK "outcome"
req centre2 GET "/exams/$EXAM/variant"
assert_status 423 "centre cannot decrypt before k shares"

step "Exam start time arrives"
if [[ $MODE == dev ]]; then
  req board1 POST /dev/clock "{\"advanceSeconds\":$((LEAD+60))}"; assert_status 200 "dev clock advanced"
else
  wait=$(( $(date -d "$START" +%s) - $(date +%s) + 5 )); echo "  waiting ${wait}s for start time..."; sleep $((wait>0?wait:0))
fi

step "Custodians release their shares (k=2)"
req custodian1 POST "/exams/$EXAM/release" '{"password":"paperseal"}'; assert_status 200 "custodian1 released"
req custodian2 POST "/exams/$EXAM/release" '{"password":"paperseal"}'; assert_status 200 "custodian2 released"
assert_eq "$(jq -r .status <<<"$BODY")" OPEN "exam status"
req custodian2 POST "/exams/$EXAM/release" '{"password":"paperseal"}'; assert_status 409 "duplicate release rejected"

step "Centre 2 reconstructs the key and decrypts its own variant"
req centre2 GET "/exams/$EXAM/variant"; assert_status 200 "variant decrypted (key + ciphertext verified)"
jq .variant <<<"$BODY" > "$OUT/centre2-variant.json"
jq -r '.variant.questions[0:3][] | "    Q\(.number). \(.text[0:60])  [\(.options|map(.id)|join(","))]"' <<<"$BODY"

step "LEAK: centre2's full paper appears on social media"
req investigator1 POST "/exams/$EXAM/leak-trace" "{\"leakedVariant\":$(cat "$OUT/centre2-variant.json")}"
assert_status 200 "trace recorded on ledger"
assert_eq "$(jq -r .method <<<"$BODY")" EXACT "method"
assert_eq "$(jq -r .matchedCentreId <<<"$BODY")" centre2 "leaked from"
assert_eq "$(jq -r .verifiedOnChain <<<"$BODY")" true "fingerprint found on-chain"

step "LEAK: only a photo of 3 questions is found"
jq '.questions |= .[2:5]' "$OUT/centre2-variant.json" > "$OUT/partial-leak.json"
req investigator1 POST "/exams/$EXAM/leak-trace" "{\"leakedVariant\":$(cat "$OUT/partial-leak.json")}"
assert_status 200 "partial trace recorded"
assert_eq "$(jq -r .method <<<"$BODY")" BEST_MATCH "method"
assert_eq "$(jq -r .matchedCentreId <<<"$BODY")" centre2 "leaked from"
assert_eq "$(jq -r .seedConsistent <<<"$BODY")" true "scored variant matches its on-chain commitment"
echo "  lead over runner-up: $(jq -r '.marginBp/100' <<<"$BODY")%"
jq -r '.ranking[] | "    \(.centreId)  score=\(.scoreBp/100)%"' <<<"$BODY"
echo "  custody of the leaked packet:"
jq -r '.custodyLog.events[] | "    #\(.seq) \(.from) -> \(.to) @ \(.location) seal=\(.sealNo)\(if .sealMismatch then " (SEAL MISMATCH)" else "" end)"' <<<"$BODY"

step "Audit trail"
req investigator1 GET "/exams/$EXAM/audit"; assert_status 200 "audit readable"
jq -r '.events | group_by(.type) | .[] | "    \(.[0].type): \(length)"' <<<"$BODY"
[[ $(jq '[.events[] | select(.detail | contains("REJECTED_TIMELOCK"))] | length' <<<"$BODY") -ge 1 ]] && pass "early attempt is on the ledger" || die "timelock attempt missing"

echo; echo "${c_green}${c_bold}All $PASS checks passed${c_off} ${c_dim}(exam $EXAM, outputs in scripts/out/)${c_off}"
