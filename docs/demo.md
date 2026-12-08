# PaperSeal Demo Guide

This guide covers a live demonstration of PaperSeal. Section 1 is a presenter script for the web dashboard, which is the main path. Section 2 covers the command-line demo, which runs the same story from `scripts/e2e-demo.sh`. Section 3 explains how to reset the data between runs.

## 0. Before the demo

Run these in one terminal, then open the dashboard:

```sh
make dev-up      # PostgreSQL and MinIO
make run         # backend with the dev ledger, http://localhost:8080
```

For real Fabric, replace `make run` with the Fabric setup in the [README](../README.md#running-on-real-fabric) and `make run-fabric`. Export `PS_JWT_SECRET` (at least 32 bytes) and `PS_MASTER_KEY` (64 hex characters) first, because the backend exits without them outside dev mode. The dashboard then shows the badge "Hyperledger Fabric" in the top bar. The dev-clock buttons are not shown, so the start time has to be a few minutes away when the exam is created.

All demo accounts use the password `paperseal`. The top bar shows the ledger mode, the ledger clock, and the signed-in user's role.

## 1. Presenter script (web dashboard)

The steps follow the order of the story. Each step has what to do, what to say, and what to point at. Use a separate browser window for each role, or log out between steps.

### Step 1: Introduce the problem and the cast

- **Screen:** the login page with the user cards.
- **Say:** question papers leak when one person can open them early, and when a leak cannot be traced. PaperSeal splits the key among custodians, enforces a time-lock on the ledger, and gives each centre its own variant.
- **Point at:** the demo story list on the login page, and the user cards for each role.

### Step 2: Board creates the exam

Sign in as `board1` (Examination Board).

1. Click **+ New** in the sidebar.
2. The form fills in the exam ID, the title *Physics Paper I*, a start time one hour ahead of the ledger time, and `k = 2`. All three custodians and all three centres are ticked by default.
3. Point out that the threshold field's maximum follows the number of ticked custodians, and that the helper line reads "any 2 of 3 custodians can open the paper".
4. Click **Create exam on ledger**.

- **Say:** this is one transaction on the ledger. It records the exam, its custodians, its centres, and the threshold.
- **Point at:** the exam card in the sidebar, which shows status `CREATED`.

### Step 3: Board uploads and seals the paper

Still as `board1`, on the **Overview** tab:

1. Click **Load sample paper**.
2. Click **Encrypt, split & seal on ledger**.
3. Read the green result card.

- **Say:** the paper is encrypted with a fresh AES-256 key. That key is split 2-of-3 with Shamir's scheme, and each share is sealed to one custodian's public key. Each centre gets a variant with its own question and option order. The commitments go on the ledger in one transaction.
- **Point at:** the **On-chain commitments** section. Show the key-share table (each custodian's `x` and commitment) and the centre-variant table (fingerprints and ciphertext hashes). Point out that no shares or seeds appear there.

### Step 4: Chain of custody

Still as `board1`, on the **Chain of custody** tab, for each centre:

1. In the handover form, choose **courier1** as the recipient. Enter a location such as *Govt Press, Mumbai*, and a seal number such as `SEAL-centre1`. Click **Sign handover**.
2. Sign in as `courier1`, open the same centre, and hand it over to the centre. Enter a location such as *centre1 strongroom*. For **centre1 only**, enter a different seal number, for example `SEAL-REPLACED`.
3. Repeat for centre2 and centre3 with matching seal numbers.

- **Say:** each handover is a signed ledger transaction. Look at the timeline for centre1. The seal number changed in transit.
- **Point at:** the red **seal mismatch** badge on the centre1 timeline entry.

### Step 5: Custodian tries to open early

Sign in as `custodian1`, open the exam, and click **Release my share**.

1. Enter the password `paperseal` in the dialog, and click **Release**.
2. Read the red result card.

- **Say:** the chaincode checks the time-lock. The request is rejected, and the rejection is now permanently on the ledger, even though nothing was opened. The backend sent no share with this attempt, so no peer received one.
- **Point at:** the result text, *Rejected: the exam has not started yet. This attempt is now permanently on the ledger.* Also point at the countdown on the Overview tab, which reads *Locked for …*.

### Step 6: Centre cannot open the paper yet

Sign in as `centre2`, open the exam, and look at the **Open paper** button.

- **Say:** the button is disabled until the exam is `OPEN`. The API also returns 423 if asked.
- **Point at:** the disabled button and the text about the key being rebuilt from released shares.

### Step 7: Start time arrives

- **In dev mode:** sign in as `board1` and click **+1 hour** in the sidebar under *Demo clock*. The ledger clock moves forward, and the countdown changes to *Unlocked: start time reached*.
- **In Fabric mode:** wait for the start time that was set in Step 2. Choose a start time a few minutes ahead when creating the exam, because there is no clock button.

### Step 8: Two custodians release their shares

1. Sign in as `custodian1`, release the share, and enter `paperseal`. The card is titled *Share released* and reads *Share accepted by the chaincode. 1/2 shares released.*
2. Sign in as `custodian2` and release. The card is titled *Threshold reached: exam is OPEN*.

- **Say:** neither custodian can open the paper alone. Once two shares are released, the exam is open.
- **Note:** the dashboard disables **Release my share** after a custodian has released, so a duplicate attempt cannot be made from the UI. The CLI demo shows the `REJECTED_DUPLICATE` case.
- **Point at:** the progress bar and the **Key shares released** figure on the exam header.

### Step 9: Centre decrypts its own variant

Sign in as `centre2`, open the exam, and click **Open paper** on the Overview tab.

1. The **Paper** tab opens with two green checks: the key matches the on-chain commitment, and the ciphertext matches the on-chain hash.
2. Click **Download JSON** to keep a copy for Step 10.

- **Say:** the centre rebuilds the key, checks it against the ledger, verifies the ciphertext hash, decrypts only its own variant, and records the access on the ledger.
- **Point at:** the access transaction ID under the checks. Also point at the questions, which are in centre2's order.

### Step 10: A copy of the paper leaks

Sign in as `investigator1` (Cyber Cell Investigator), open the exam, and go to the **Leak trace** tab.

**Full copy.** Click **Upload leaked JSON** and choose the file downloaded in Step 9. Click **Trace leak & record on ledger**.

- **Say:** a complete copy is matched exactly against the fingerprints committed before the exam.
- **Point at:** the heading *Leaked from centre2*, the **EXACT** badge, and the **exact fingerprint found on-chain** badge.

**Partial copy.** Upload the same file again, click **Keep only 3 questions**, and trace again.

- **Say:** a partial copy is scored against every centre. The best match is accepted only when it scores at least 60% and leads the next centre by at least 10 points.
- **Expect:** `BEST_MATCH`, with centre2 at the top of the ranking bars.
- **Note:** the three questions are chosen at random, so the result can occasionally be `INCONCLUSIVE`. That is a deliberate threshold outcome, not a fault. The [CLI demo](#2-command-line-demo) uses a fixed selection.
- **Point at:** the ranking bars, the **statistical match** badge with the lead over the next centre, the **scored variant = committed variant** badge, and the chain of custody for the matched packet. A statistical match is never shown as verified on-chain. This is centre2's packet, which has no seal mismatch. To show the mismatch from Step 4, repeat Steps 9 and 10 with `centre1`, whose timeline shows the **seal mismatch** badge.

### Step 11: Show the audit trail

Sign in as `board1` or `investigator1`, and open the **Audit trail** tab.

- **Say:** every action is in the trail, including the rejected release, the seal mismatch, and each trace.
- **Point at:** the entries typed `RELEASE_ATTEMPT` with `REJECTED_TIMELOCK`, `HANDOVER` with `SEAL_MISMATCH`, and `LEAK_TRACE`. A `PAPER_ACCESS` entry ends with `CUSTODY_NOT_DELIVERED` if a centre opened a packet that was never delivered to it. Open **Exam record history** to show each committed version of the exam record.

The **Release attempts** tab, visible to `board1` and `investigator1`, shows the same attempts with rejected rows highlighted.

### Closing

- **Say:** no one person can open the paper early, the time-lock is in the chaincode and cannot be skipped, and any leak points back to a centre with evidence on the ledger.
- **Point at:** the mode badge in the top bar, so the audience sees whether this was the dev ledger or Fabric.

## 2. Command-line demo

`make e2e` runs the same story against a running backend, with pass and fail checks at each step. It needs `curl` and `jq`. It writes two files to `scripts/out/`: `centre2-variant.json` (centre2's decrypted paper) and `partial-leak.json` (three of its questions).

```sh
make dev-up
make run            # terminal 1
make e2e            # terminal 2
```

The script performs these steps:

| Step | What it checks |
| --- | --- |
| Log in | All nine demo users sign in |
| Create exam | `k = 2` of 3 custodians, 3 centres. The start time is an hour ahead in dev mode. |
| Seal | Paper uploaded. Status `SEALED`. Each centre's fingerprint and ciphertext hash is printed. |
| Chain of custody | Board to courier to each centre. centre1's second handover uses a different seal, so a mismatch is flagged. |
| Early release | `custodian1` gets 423 with `REJECTED_TIMELOCK`. `centre2` gets 423 before any share is released. |
| Start time | Dev mode advances the demo clock. Fabric mode waits for the start time. |
| Release | `custodian1` and `custodian2` release. The status becomes `OPEN`. A second release by `custodian2` gets 409. |
| Decrypt | `centre2` gets 200 with its variant. The key and ciphertext are verified. |
| Full leak | `EXACT`, attributed to `centre2`, with `verifiedOnChain` true |
| Partial leak | Three questions. `BEST_MATCH`, attributed to `centre2`, with `seedConsistent` true. The script prints the lead over the runner-up. |
| Audit | The early attempt is on the ledger. |

Each check prints `PASS` or stops the script with `FAIL`. Fabric mode waits for the start time, and `FABRIC_LEAD` (default 90 seconds) sets how far ahead the start time is set.

## 3. Resetting the data

The dev ledger, the users' sealed shares and the demo clock are all stored in PostgreSQL and MinIO. Run these steps to start clean:

1. Stop the backend (Ctrl-C in the `make run` terminal).
2. Run `make dev-reset`. This stops the containers and deletes the PostgreSQL and MinIO volumes.
3. Run `make dev-up`, then `make run`. The backend creates the demo users again at start-up.

| Command | Effect |
| --- | --- |
| `make dev-down` | Stops the containers and keeps all data. The dev clock stays where it was. |
| `make dev-reset` | Stops the containers and deletes all data, including the dev clock and every exam |

Without a reset, the old exams stay in the sidebar, and the dev clock stays advanced by any earlier **+10 min** or **+1 hour** clicks, so the ledger time runs ahead of the wall clock. Reset before each live demonstration.

For Fabric mode, `make fabric-down` tears down the test network and removes `network/identities/`. Run `make fabric-up`, `make fabric-deploy` and `make fabric-enroll` again to recreate it.
