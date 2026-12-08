# PaperSeal Chaincode Reference

This document describes the business rules implemented in `chaincode/core` and exposed by the Fabric contract in `chaincode/contract/contract.go`. The same core code runs in the dev ledger (see [architecture.md](architecture.md), section 3), so the rules here apply to both modes.

## 1. Overview

- **Entry point:** `chaincode/main.go` starts a `contractapi` chaincode named `PaperSeal`, version `1.0.0`.
- **Contract:** `PaperSealContract` in `contract/contract.go` has 17 transaction and query functions. Each one decodes its arguments and calls the matching function in `core`.
- **Argument style:** structured inputs are passed as one JSON string and decoded with `DisallowUnknownFields`, so an unexpected field is an `INVALID` error. Identifiers and hashes are passed as plain strings.
- **Writes and reads:** functions named `Get*`, `List*` and `Find*` are queries. The rest are transactions that write ledger state.
- **One audit record per write:** every mutating transaction writes exactly one `AUDIT` record and emits it as the chaincode event named after the audit type.

## 2. Identity and roles

Every call reads the caller's X.509 identity. The `caller()` helper in `core/access.go` requires two attributes, `role` and `pid`, and checks that the role is allowed for the caller's MSP.

| Role | Allowed MSPs |
| --- | --- |
| `board` | Org1MSP |
| `custodian` | Org1MSP, Org2MSP |
| `courier` | Org1MSP |
| `centre` | Org1MSP |
| `investigator` | Org1MSP, Org2MSP |

### Custodian organisation binding

Each custodian is bound to one organisation when the exam is created. `CreateExam` takes `custodianMsps`, one entry per custodian in the same order, and each entry must be an MSP allowed for the custodian role. The stored `Exam` keeps the list as `custodianMsps`. The backend fills this list from each custodian's database record, so the board does not supply it.

A custodian's release is accepted only if the caller's `pid` matches the custodian ID and the caller's MSP matches that custodian's recorded MSP. A caller from the other organisation who presents the same custodian ID is recorded as `REJECTED_UNAUTHORIZED`.

`ReleaseShare` is the one function that does not call `caller()`. It reads the identity directly, so that a caller who is not the named custodian produces a recorded outcome instead of an error.

## 3. Ledger key schema

Keys are Fabric composite keys. The shim format is `\x00<TYPE>\x00<attr1>\x00<attr2>\x00...`. The dev store builds the same format, and a test checks that the two agree.

| Object type | Key attributes | Value (struct) | Written by | Notes |
| --- | --- | --- | --- | --- |
| `EXAM` | `examId` | `Exam` | `CreateExam`, `SealExam`, `ReleaseShare` | Updated on every accepted release. History of this key is the exam record history. |
| `SHARE` | `examId`, `custodianId` | `ShareCommitment` | `SealExam` | Commitment and sealed-share hash only. |
| `VARIANT` | `examId`, `centreId` | `VariantCommitment` | `SealExam` | Fingerprint hash and ciphertext hash. |
| `FPIDX` | `examId`, `fingerprintHash` | `FPIndex` (`centreId`) | `SealExam` | Lets an exact match find its centre in one lookup. |
| `CUSTODY` | `examId`, `centreId` | `CustodyState` | `SealExam`, `Handover` | Current holder, seal number, sequence, delivered flag. |
| `HANDOVER` | `examId`, `centreId`, `seq` (6 digits) | `CustodyEvent` | `Handover` | One per signed handover. |
| `RELEASE` | `examId`, `custodianId` | `ShareRelease` | `ReleaseShare` (accepted only) | Contains the share and salt in hex. |
| `ATTEMPT` | `examId`, `txId` | `ReleaseAttempt` | `ReleaseShare` (every outcome) | Records the outcome. Contains no share. |
| `ACCESS` | `examId`, `centreId`, `txId` | `AccessRecord` | `LogPaperAccess` | One per centre decryption. |
| `LEAK` | `examId`, `traceId` | `LeakTrace` | `RecordLeakTrace` | |
| `AUDIT` | `examId`, `txId` | `AuditEvent` | Every mutating transaction | |

Structured values carry a `docType` field: `exam`, `share`, `variant`, `fpidx`, `custody`, `handover`, `release`, `attempt`, `access`, `leak`, `audit`.

## 4. Data structures

| Struct | Main fields | Notes |
| --- | --- | --- |
| `Exam` | `examId`, `title`, `startTime`, `k`, `n`, `custodians`, `custodianMsps`, `centres`, `status`, `paperHash`, `keyCommitment`, `releasedCount`, `createdBy`, `createdByMsp`, `createdAt`, `sealedAt`, `openedAt` | `custodianMsps` is parallel to `custodians`. `paperHash` is the SHA-256 of the master ciphertext. `sealedAt` and `openedAt` are transaction times. |
| `ShareCommitment` | `custodianId`, `x`, `commitment`, `sealedShareHash` | `commitment` is `sha256(share ‖ salt)`. |
| `ShareRelease` | `custodianId`, `x`, `share`, `salt`, `releasedBy`, `releasedAt`, `txId` | Written only for accepted releases. |
| `ReleaseAttempt` | `custodianId`, `txId`, `txTime`, `caller`, `callerMsp`, `outcome`, `detail` | One per call that passes the input checks. |
| `ReleaseResult` | `accepted`, `outcome`, `releasedCount`, `k`, `status`, `txId` | Returned to the caller. |
| `VariantCommitment` | `centreId`, `fingerprintHash`, `ciphertextHash` | |
| `CustodyState` | `centreId`, `holder`, `sealNo`, `seq`, `delivered` | `holder` starts as the board user who sealed. |
| `CustodyEvent` | `centreId`, `seq`, `from`, `fromMsp`, `to`, `location`, `sealNo`, `sealMismatch`, `note`, `txId`, `timestamp` | |
| `CustodyLog` | `state`, `events` | Returned by `GetCustodyLog`. |
| `AccessRecord` | `centreId`, `accessor`, `txId`, `timestamp` | |
| `LeakTrace` | `traceId`, `investigator`, `observedHash`, `fingerprintHash`, `matchedCentreId`, `method`, `scoreBp`, `verifiedOnChain`, `txId`, `timestamp` | `verifiedOnChain` is true only for `EXACT`. |
| `AuditEvent` | `txId`, `timestamp`, `type`, `actor`, `actorMsp`, `detail` | Types: `EXAM_CREATED`, `EXAM_SEALED`, `RELEASE_ATTEMPT`, `EXAM_OPENED`, `HANDOVER`, `PAPER_ACCESS`, `LEAK_TRACE`. |
| `HistoryEntry` | `txId`, `timestamp`, `isDelete`, `value` | `value` is the JSON of one version of the exam record. |

Input structs, decoded strictly:

| Input | Fields |
| --- | --- |
| `CreateExamInput` | `examId`, `title`, `startTime`, `k`, `custodians`, `custodianMsps`, `centres` |
| `SealExamInput` | `examId`, `paperHash`, `keyCommitment`, `shares` (`custodianId`, `x`, `commitment`, `sealedShareHash`), `variants` (`centreId`, `fingerprintHash`, `ciphertextHash`) |
| `HandoverInput` | `examId`, `centreId`, `to`, `location`, `sealNo`, `note` |
| `LeakTraceInput` | `examId`, `traceId`, `observedHash`, `fingerprintHash`, `matchedCentreId`, `method`, `scoreBp`, `verifiedOnChain` |

## 5. Functions

Validation rules shared by several functions:

| Rule | Definition |
| --- | --- |
| ID | `^[A-Za-z0-9_.-]{3,64}$` |
| Hash | 64 lowercase hex characters |
| Hex | Lowercase hex of even length within the stated bounds |
| Time | RFC 3339 |
| Limits | Title 1–200 bytes, custodians 2–16 unique IDs, centres 1–50 unique IDs |

### 5.1 Exam lifecycle and visibility

| Function | Arguments | Caller | Validation | Effects and return |
| --- | --- | --- | --- | --- |
| `CreateExam` | `inputJSON` | `board` | ID valid. Title 1–200 bytes. `startTime` parses and is strictly after the transaction time. Custodians 2–16 unique valid IDs, and `custodianMsps` has one allowed custodian MSP per custodian. Centres 1–50 unique valid IDs. `2 ≤ k ≤ n` where `n` is the number of custodians. The exam must not exist. | Writes `EXAM` with status `CREATED`, the creator's ID and MSP, and `custodianMsps`. Writes `AUDIT` `EXAM_CREATED`. Returns `Exam`. Errors: `FORBIDDEN`, `INVALID`, `CONFLICT`. |
| `SealExam` | `inputJSON` | `board`, and the caller's `pid` must equal `createdBy` | Exam status is `CREATED`. Transaction time is before the start time. `paperHash` and `keyCommitment` are hashes. `shares` has exactly one entry per custodian, each with a unique custodian and a unique `x` in 1–255, and both hashes valid. `variants` has exactly one entry per centre, each with a unique centre and a valid hash pair, and fingerprint hashes are unique across the exam. | Writes `SHARE` per custodian, `VARIANT` per centre, `FPIDX` per centre, and `CUSTODY` per centre with the sealer as holder. Sets status `SEALED`, `paperHash`, `keyCommitment` and `sealedAt`. Writes `AUDIT` `EXAM_SEALED`. Returns `Exam`. Errors: `FORBIDDEN`, `STATE`, `INVALID`. |
| `GetExam` | `examID` | Any valid identity. Custodians and centres must be participants. | Exam exists. Caller can view it (see visibility below). | Returns `Exam`. Errors: `NOT_FOUND`, `FORBIDDEN` (not a participant). |
| `ListExams` | none | Any valid identity | None. | Returns the exams the caller can view, sorted by `examId`. |
| `GetShareCommitments` | `examID` | Any valid identity. Custodians and centres must be participants. | Same as `GetExam`. | Returns the `ShareCommitment` list. Commitments only, never shares. |
| `GetVariantCommitments` | `examID` | `board`, `investigator` (all centres), `centre` (own centre only) | Exam exists. A centre must be in the exam. | Returns `VariantCommitment` list. |
| `FindVariantByFingerprint` | `examID`, `fpHash` | `board`, `investigator` | Exam exists. `fpHash` is a hash. | Returns the `VariantCommitment` for the centre in the `FPIDX` entry. Error: `NOT_FOUND` if no entry. |

Visibility rule (`canView` in `core/access.go`): `board`, `investigator` and `courier` can view every exam. A `custodian` can view an exam only if its ID is in the exam's custodian list. A `centre` can view an exam only if its ID is in the exam's centre list.

### 5.2 Key-share release

| Function | Arguments | Caller | Validation | Effects and return |
| --- | --- | --- | --- | --- |
| `ReleaseShare` | `examID`, `custodianID`, optional transient `share` and `salt` | Any identity. The outcome records whether the caller is the named custodian. | Exam exists (`NOT_FOUND`). `custodianID` is well-formed (`INVALID`). Unknown but well-formed custodian IDs are not errors. The share and salt are checked only after the time-lock (see section 6). | Returns `ReleaseResult` with the outcome in section 6. Every outcome that reaches the policy checks writes `ATTEMPT` and `AUDIT`. An accepted outcome also writes `RELEASE` and updates `EXAM`. |
| `GetReleasedShares` | `examID` | `board`, `centre` (only if the centre is in the exam) | Exam exists. | Returns the `ShareRelease` list, which includes shares and salts. |
| `GetReleaseAttempts` | `examID` | `board`, `investigator` | Exam exists. | Returns all `ReleaseAttempt` records sorted by transaction time, then transaction ID. |

The share and salt are passed as transient data, under the keys `share` and `salt`. The contract wrapper reads them and passes them on. Missing or empty values are not an error at this layer. They are treated as a malformed share after the time-lock passes.

### 5.3 Chain of custody

| Function | Arguments | Caller | Validation | Effects and return |
| --- | --- | --- | --- | --- |
| `Handover` | `inputJSON` | `board`, `courier`, `centre`, and the caller must be the current holder | Exam status is `SEALED` or `OPEN`. `centreId` is in the exam. `to` is a valid ID. `location` is 1–200 bytes. `sealNo` is 1–64 bytes. `note` is 0–500 bytes. The packet is not yet delivered. `to` differs from the caller. | Writes `HANDOVER` with `seq` equal to the previous sequence plus one. Updates `CUSTODY`: holder becomes `to`, `seq` updates, and `delivered` is true when `to` equals the centre. The first `sealNo` is recorded. A later different seal number sets `sealMismatch`. Writes `AUDIT` `HANDOVER`. Returns `CustodyEvent`. Errors: `FORBIDDEN`, `STATE`, `INVALID`, `NOT_FOUND`. |
| `GetCustodyLog` | `examID`, `centreID` | `board`, `investigator`, `courier`, `centre` (own centre only) | Exam exists. Custody record exists. | Returns `CustodyLog` with the current state and every handover in sequence order. |

The chaincode checks that `to` is a well-formed ID. It does not check that the recipient is a courier, the board, or the centre itself. The backend does that check before submission (see [api.md](api.md), section 4.13).

### 5.4 Access and leak tracing

| Function | Arguments | Caller | Validation | Effects and return |
| --- | --- | --- | --- | --- |
| `LogPaperAccess` | `examID` | `centre` (must be in the exam) | Exam status is `OPEN`. | Writes `ACCESS` and `AUDIT` `PAPER_ACCESS`. Returns `AccessRecord`. Every call writes a new record. If the centre's packet was never delivered to it, the audit detail ends with `CUSTODY_NOT_DELIVERED`. The access is still recorded. |
| `RecordLeakTrace` | `inputJSON` | `investigator` | Exam status is not `CREATED`. `traceId` is a valid ID and not already used. `observedHash` is a hash. `scoreBp` is 0–10000. Method rules below. | Writes `LEAK` and `AUDIT` `LEAK_TRACE`. Returns `LeakTrace`. |
| `GetLeakTraces` | `examID` | `board`, `investigator` | Exam exists. | Returns all `LeakTrace` records sorted by timestamp, then transaction ID. |

Method rules for `RecordLeakTrace`:

| Method | Required input | Check | Stored `verifiedOnChain` | Stored `fingerprintHash` |
| --- | --- | --- | --- | --- |
| `EXACT` | `fingerprintHash` (hash), `matchedCentreId` | The fingerprint index must hold this hash, and it must belong to `matchedCentreId`. Otherwise `INVALID`. | `true` | As supplied |
| `BEST_MATCH` | `fingerprintHash` (hash), `matchedCentreId` | `fingerprintHash` must equal the committed fingerprint of `matchedCentreId`. Otherwise `INVALID`. `NOT_FOUND` if that centre has no variant. | Always `false` | As supplied (equal to the commitment) |
| `INCONCLUSIVE` | none | `matchedCentreId` and `fingerprintHash` are cleared. | `false` | Empty |
| other | | `INVALID` | | |

A `BEST_MATCH` record shows that the fingerprint used for scoring is the committed one. It does not prove the score. The chaincode stores `scoreBp` as supplied and cannot recompute it, because it has no seeds. See [threat-model.md](threat-model.md).

### 5.5 Audit and history

| Function | Arguments | Caller | Validation | Effects and return |
| --- | --- | --- | --- | --- |
| `GetAuditTrail` | `examID` | `board`, `investigator` | Exam exists. | Returns all `AuditEvent` records sorted by timestamp, then transaction ID. |
| `GetExamHistory` | `examID` | `board`, `investigator` | None beyond the role check. | Returns `HistoryEntry` for each committed version of the `EXAM` key. Fabric returns newest first. |

## 6. ReleaseShare outcomes

`ReleaseShare` checks the inputs first, then runs the policy checks below in order. The first failing policy check decides the outcome.

```mermaid
flowchart TD
    START["ReleaseShare called"] --> E1{"Exam exists and<br/>custodianID is well-formed?"}
    E1 -- no --> ERR["Error PSERR|NOT_FOUND or INVALID<br/>transaction not committed"]
    E1 -- yes --> C0{"custodianID is a custodian<br/>of this exam?"}
    C0 -- no --> U["REJECTED_UNAUTHORIZED"]
    C0 -- yes --> C1{"Caller is that custodian,<br/>with the recorded MSP?"}
    C1 -- no --> U
    C1 -- yes --> C2{"Transaction time and peer clock<br/>within 5 minutes of each other?"}
    C2 -- no --> K["REJECTED_CLOCK_SKEW"]
    C2 -- yes --> C3{"Exam status SEALED or OPEN?"}
    C3 -- no --> S["REJECTED_STATE"]
    C3 -- yes --> C4{"Transaction time AND peer clock<br/>both at or after start time?"}
    C4 -- no --> T["REJECTED_TIMELOCK"]
    C4 -- yes --> C5{"Release record already exists?"}
    C5 -- yes --> D["REJECTED_DUPLICATE"]
    C5 -- no --> C6{"Share and salt present<br/>and well-formed?"}
    C6 -- no --> B["REJECTED_BAD_SHARE"]
    C6 -- yes --> C7{"sha256(share ‖ salt) equals<br/>the on-chain commitment?"}
    C7 -- no --> B
    C7 -- yes --> A["ACCEPTED: write RELEASE,<br/>count plus one, OPEN if count equals k"]
```

| Outcome | Condition | Ledger effect | HTTP status (REST) |
| --- | --- | --- | --- |
| `ACCEPTED` | All checks pass | `RELEASE` written with share and salt. `releasedCount` increases. Status becomes `OPEN` when the count reaches `k`. `ATTEMPT` and `AUDIT` written (`EXAM_OPENED` if this release opened the exam). | 200 |
| `REJECTED_UNAUTHORIZED` | Custodian ID is not in this exam, or the caller is not that custodian with the recorded MSP | `ATTEMPT` and `AUDIT`. No share is stored. | 403 |
| `REJECTED_CLOCK_SKEW` | Transaction time differs from the endorsing peer's clock by more than 5 minutes | `ATTEMPT` and `AUDIT`. The detail string is constant. | 409 |
| `REJECTED_STATE` | Exam is `CREATED` | `ATTEMPT` and `AUDIT` | 409 |
| `REJECTED_TIMELOCK` | Transaction time, or the endorsing peer's clock, is before the start time | `ATTEMPT` and `AUDIT` | 423 |
| `REJECTED_DUPLICATE` | This custodian has already released | `ATTEMPT` and `AUDIT` | 409 |
| `REJECTED_BAD_SHARE` | Share or salt is missing or malformed (only checked after the time-lock), or does not match the commitment | `ATTEMPT` and `AUDIT` | 422 |
| Error `PSERR\|NOT_FOUND`, `PSERR\|INVALID`, `PSERR\|INTERNAL` | Unknown exam, malformed custodian ID, or a missing commitment record | Nothing. The transaction fails. | 404, 400 or 500 |

Accepted releases after the threshold is reached are still accepted and counted. The status stays `OPEN`.

### Why the checks are in this order

- **Unknown custodians are logged, not errors.** An unknown custodian ID is recorded as `REJECTED_UNAUTHORIZED`, so that an attempt with a made-up ID is also on the ledger.
- **The organisation is part of the identity check.** The caller's MSP must equal the MSP recorded for that custodian when the exam was created. This blocks cross-organisation impersonation of a custodian who has the same ID in the other organisation.
- **The time-lock needs both clocks.** The check is `txTime < start` or `peerClock < start`. The client-supplied transaction time therefore cannot pass the time-lock on its own, and a forward-dated transaction gets nothing from the skew window. A release is accepted only when both the transaction time and the endorsing peer's clock are at or after the start time.
- **The time-lock is checked before the share is inspected.** An attempt before start always returns `REJECTED_TIMELOCK`, even if the share is wrong or missing. An insider who submits guesses early learns nothing about whether a guess is valid. The test `TestEarlyBadShareStillReportsTimelock` checks this.
- **Early attempts need no share.** The backend sends early attempts without the share, so no peer of either organisation receives the share before start. The test `TestEarlyAttemptNeedsNoShare` checks this.
- **Policy rejections are committed, not errors.** Early, unauthorised, duplicate and bad-share attempts all produce a permanent `ATTEMPT` record. Errors are reserved for input that cannot be interpreted at all, and errors are not committed.
- **The share never reaches a block on a rejection.** It arrives as transient data, and only an accepted release writes it into state.
- **Clock-skew details are constant.** The detail text of `REJECTED_CLOCK_SKEW` does not include the measured skew. Every endorsing peer therefore produces the same write set, and endorsement succeeds only when the peers agree.

## 7. Error format

Errors are typed values with the text form `PSERR|CODE|msg`.

| Code | Meaning | HTTP status from the REST layer |
| --- | --- | --- |
| `INVALID` | Bad argument or failed validation | 400 |
| `FORBIDDEN` | Wrong role, wrong MSP, not the current holder or creator, or not a participant of the exam | 403 |
| `NOT_FOUND` | Exam, custody record or variant does not exist | 404 |
| `CONFLICT` | Exam or trace already exists | 409 |
| `STATE` | Operation not allowed in the current exam status, or packet already delivered | 409 |
| `INTERNAL` | Storage or encoding failure | 500 |

Fabric carries the text in gRPC error details. `backend/internal/ledger/ledger.go` extracts the code and message with the pattern `PSERR\|([A-Z_]+)\|([^\n]*)`. When several gateway details are joined, only the first one is kept. The REST layer returns the same code.

## 8. Access matrix

Rows are functions and columns are roles. `✓` means allowed. `participant` means allowed only when the caller's ID is in the exam's custodian or centre list. `own` means allowed only for the caller's own centre. `creator` means the caller must be the user who created the exam.

| Function | board | custodian | courier | centre | investigator |
| --- | --- | --- | --- | --- | --- |
| `CreateExam` | ✓ | | | | |
| `SealExam` | ✓ (creator) | | | | |
| `ReleaseShare` | records `REJECTED_UNAUTHORIZED` for non-custodians | ✓ (named custodian with recorded MSP only) | records `REJECTED_UNAUTHORIZED` | records `REJECTED_UNAUTHORIZED` | records `REJECTED_UNAUTHORIZED` |
| `Handover` | ✓ (holder only) | | ✓ (holder only) | ✓ (holder only) | |
| `LogPaperAccess` | | | | ✓ (participant, `OPEN` only) | |
| `RecordLeakTrace` | | | | | ✓ |
| `GetExam` | ✓ | ✓ (participant) | ✓ | ✓ (participant) | ✓ |
| `ListExams` | ✓ (all) | ✓ (participant exams) | ✓ (all) | ✓ (participant exams) | ✓ (all) |
| `GetShareCommitments` | ✓ | ✓ (participant) | ✓ | ✓ (participant) | ✓ |
| `GetReleasedShares` | ✓ | | | ✓ (participant) | |
| `GetVariantCommitments` | ✓ | | | ✓ (own centre) | ✓ |
| `FindVariantByFingerprint` | ✓ | | | | ✓ |
| `GetCustodyLog` | ✓ | | ✓ | ✓ (own centre) | ✓ |
| `GetReleaseAttempts` | ✓ | | | | ✓ |
| `GetLeakTraces` | ✓ | | | | ✓ |
| `GetAuditTrail` | ✓ | | | | ✓ |
| `GetExamHistory` | ✓ | | | | ✓ |

Every function also requires a valid identity with `role` and `pid` attributes, and a role allowed for the caller's MSP. `ReleaseShare` is the exception described in section 2.

The REST layer adds restrictions on top of this matrix. Custodian-only and centre-only endpoints check the role before reaching the ledger. The centre's variant is also decrypted only for a centre that is in the exam. See [api.md](api.md).
