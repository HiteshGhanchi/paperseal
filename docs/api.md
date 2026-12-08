# PaperSeal REST API

All routes are defined in `backend/internal/api/router.go`. The API serves JSON under `/api`. Static files are served at `/` (the dashboard) and `/sample/` (the sample paper). The API has no pagination, and request bodies are limited to 4 MiB.

## 1. Authentication and configuration

| Item | Detail |
| --- | --- |
| Login | `POST /api/auth/login` with `{"username","password"}`. The username is the user ID. Passwords are checked with bcrypt. For an unknown username, the password is still checked against a fixed dummy hash, so response time does not reveal which usernames exist. |
| Token | HS256 JWT with claims `sub` (user ID), `role`, `msp`, `iat`, `exp`. The default lifetime is 8 hours. The secret is `PS_JWT_SECRET`, which must be at least 32 bytes. |
| Header | `Authorization: Bearer <token>` |
| Per-request check | The middleware loads the user from PostgreSQL by `sub`. The role used for authorisation comes from the database, not from the token. |

Secrets that the backend reads from the environment:

| Variable | Requirement |
| --- | --- |
| `PS_JWT_SECRET` | At least 32 bytes, in every mode |
| `PS_MASTER_KEY` | 64 hex characters (32 bytes). It encrypts the variant seeds. |
| `PS_MODE` | `dev` or `fabric` |

Outside dev mode (`PS_MODE=fabric`), `PS_JWT_SECRET` and `PS_MASTER_KEY` must both be set, or the backend exits at start-up. In dev mode, a missing value falls back to a built-in development value and the backend logs a warning.

Role names are `board`, `custodian`, `courier`, `centre`, `investigator`. Each endpoint below lists the roles that `router.go` allows. A role that is not listed gets `403 FORBIDDEN` from the role middleware before the handler runs. "Public" means no token is needed, and "Any" means any authenticated user.

## 2. Error format

Errors use one shape:

```json
{"error": {"code": "STATE", "message": "exam is SEALED, expected CREATED"}}
```

The error handler (`api/errors.go`) checks the error sources in this order.

| Source | Example codes | Status |
| --- | --- | --- |
| Service (`service.Error`) | `UNAUTHORIZED`, `FORBIDDEN`, `NOT_FOUND`, `INVALID`, `CONFLICT`, `STATE`, `LOCKED`, `INTEGRITY`, `LEDGER_UNKNOWN`, `INTERNAL` | Set by the service |
| Ledger (`PSERR` error, mapped by `errors.go`) | `INVALID` 400, `FORBIDDEN` 403, `NOT_FOUND` 404, `CONFLICT` 409, `STATE` 409 | Mapped from the ledger code. Other codes become 500. |
| Fiber (for example, a body over 4 MiB) | `HTTP` | The Fiber status code |
| Anything else | `INTERNAL` | 500, with the detail logged on the server |

The release endpoint is the one exception to the error shape. A policy-rejected release returns the `ReleaseResult` body with an `outcome` field, as described in section 4.10.

## 3. Endpoint summary

| # | Method | Path | Roles | Success | Section |
| --- | --- | --- | --- | --- | --- |
| 1 | GET | `/api/health` | Public | 200 | 4.1 |
| 2 | POST | `/api/auth/login` | Public | 200 | 4.2 |
| 3 | GET | `/api/me` | Any | 200 | 4.3 |
| 4 | GET | `/api/users` | board | 200 | 4.4 |
| 5 | GET | `/api/exams` | Any (filtered per role) | 200 | 4.5 |
| 6 | POST | `/api/exams` | board | 201 | 4.6 |
| 7 | GET | `/api/exams/:id` | Any (participants for custodian and centre) | 200 | 4.7 |
| 8 | POST | `/api/exams/:id/paper` | board | 200 | 4.8 |
| 9 | GET | `/api/exams/:id/my-share` | custodian | 200 | 4.9 |
| 10 | POST | `/api/exams/:id/release` | custodian | 200 (or outcome status) | 4.10 |
| 11 | GET | `/api/exams/:id/attempts` | board, investigator | 200 | 4.11 |
| 12 | GET | `/api/exams/:id/variant` | centre | 200 | 4.12 |
| 13 | POST | `/api/exams/:id/custody/:centre/handover` | board, courier, centre | 200 | 4.13 |
| 14 | GET | `/api/exams/:id/custody/:centre` | board, investigator, courier, centre | 200 | 4.14 |
| 15 | POST | `/api/exams/:id/leak-trace` | investigator | 200 | 4.15 |
| 16 | GET | `/api/exams/:id/leak-traces` | board, investigator | 200 | 4.16 |
| 17 | GET | `/api/exams/:id/audit` | board, investigator | 200 | 4.17 |
| 18 | GET | `/api/dev/clock` | board (dev mode only) | 200 | 4.18 |
| 19 | POST | `/api/dev/clock` | board (dev mode only) | 200 | 4.18 |

## 4. Endpoints

### 4.1 `GET /api/health`

Public. Returns the ledger mode and time.

Response 200:

```json
{"mode": "dev", "ledgerTime": "2026-12-08T10:00:00Z", "clockOffsetSeconds": 0}
```

`mode` is `dev` or `fabric`. `ledgerTime` is RFC 3339 with whole seconds. `clockOffsetSeconds` is non-zero only in dev mode after the demo clock is advanced.

### 4.2 `POST /api/auth/login`

Public.

Request: `{"username": "board1", "password": "paperseal"}`

| Status | Code | When |
| --- | --- | --- |
| 200 | | Credentials match. Response: `{"token": "<jwt>", "user": {...}}` |
| 400 | `INVALID` | Body is not JSON |
| 401 | `UNAUTHORIZED` | Unknown user or wrong password. The two cases give the same response. |

### 4.3 `GET /api/me`

Any authenticated user. Returns the caller's user record.

Response 200: `{"id": "board1", "displayName": "Examination Board", "role": "board", "msp": "Org1MSP"}`

### 4.4 `GET /api/users`

Role `board`. Optional query `role` filters the list. Returns user records without password hashes or key material.

Response 200: array of user records (`id`, `displayName`, `role`, `msp`).

### 4.5 `GET /api/exams`

Any authenticated user. The list is filtered by role, both in the chaincode and in the service.

| Role | Returned exams |
| --- | --- |
| `custodian` | Exams where the user is a custodian |
| `centre` | Exams where the user is a centre |
| `courier` | Exams whose status is not `CREATED` |
| `board`, `investigator` | All exams |

Response 200: array of `Exam` objects. Fields: `docType`, `examId`, `title`, `startTime`, `k`, `n`, `custodians`, `custodianMsps`, `centres`, `status`, `paperHash`, `keyCommitment`, `releasedCount`, `createdBy`, `createdByMsp`, `createdAt`, `sealedAt`, `openedAt`.

### 4.6 `POST /api/exams`

Role `board`.

Request, which maps to `CreateExamInput`:

```json
{
  "examId": "EXAM-2026-PHY1",
  "title": "Physics Paper I",
  "startTime": "2026-12-08T11:00:00Z",
  "k": 2,
  "custodians": ["custodian1", "custodian2", "custodian3"],
  "centres": ["centre1", "centre2", "centre3"]
}
```

The request does not include `custodianMsps`. The backend fills it from each custodian's database record, so every custodian is bound to the organisation they are registered in.

Before the ledger call, each custodian must be a registered `custodian` and each centre a registered `centre`. The backend then inserts the exam row in PostgreSQL before calling the ledger. If the ledger rejects the exam (a definite chaincode error), the row is deleted. If the outcome is unknown, the row is kept and the error is returned, so a retry with the same exam ID gets `409 CONFLICT`. The ledger checks the rest of the rules in [chaincode.md, section 5.1](chaincode.md#51-exam-lifecycle).

| Status | Code | When |
| --- | --- | --- |
| 201 | | Exam created. Response: `Exam`. |
| 400 | `INVALID` | Body is not JSON, a user is not registered with the right role, `startTime` is not RFC 3339, or a ledger rule fails |
| 403 | `FORBIDDEN` | Not a board user |
| 409 | `CONFLICT` | An exam with this ID already exists, in PostgreSQL or on the ledger |
| 500 | `INTERNAL` | Ledger call failed without a chaincode code (outcome unknown). The PostgreSQL row is kept. |

### 4.7 `GET /api/exams/:id`

Any authenticated user. A custodian or centre must be a participant of the exam. Board, investigator and courier can read every exam.

Response 200:

```json
{
  "exam": { ... },
  "paper": {"ciphertextHash": "...", "keyCommitment": "...", "questionCount": 10, "sealTx": "..."},
  "shareCommitments": [ ... ],
  "variants": [ ... ],
  "ledgerTime": "2026-12-08T10:00:00Z"
}
```

`paper` is `null` before sealing. `variants` is omitted for roles other than `board` and `investigator`. `shareCommitments` is visible to participants only. It contains no shares.

| Status | Code | When |
| --- | --- | --- |
| 200 | | Detail returned |
| 403 | `FORBIDDEN` | Custodian or centre is not a participant of the exam |
| 404 | `NOT_FOUND` | No such exam |

### 4.8 `POST /api/exams/:id/paper`

Role `board`. The caller must be the exam's creator. The body is the question paper.

Request:

```json
{
  "title": "Physics Paper I",
  "questions": [
    {"id": "Q1", "text": "...", "options": [{"id": "A", "text": "..."}, {"id": "B", "text": "..."}]}
  ]
}
```

Validation rules: title 1–200 bytes; 2–200 questions; question and option IDs match `^[A-Za-z0-9_.-]{1,32}$`; IDs are unique within their scope; each question has text and 2–8 options. In addition, the paper must have at least 10^6 distinct possible variant orderings. The count is the question count factorial times the option-count factorial of each question. Smaller papers are rejected, because centre fingerprints could collide for them.

Each upload gets its own object keys, `exams/<examId>/<uploadId>/master.psl` and `exams/<examId>/<uploadId>/variants/<centre>.psl`. The keys are stored in PostgreSQL. Each centre's variant order comes from a fresh 32-byte seed. If a fingerprint collides with one already drawn for this exam, the seed is drawn again. More than 20 failed re-draws fail the request with 400.

Before encryption, the service claims the exam in PostgreSQL by inserting the `papers` row. Only one claim can exist per exam. The ledger call comes after the claim.

Response 200: `SealResult`, with `exam`, `paperHash`, `keyCommitment`, `variants` (each with `centreId`, `fingerprintHash`, `ciphertextHash`) and `txId`.

| Status | Code | When |
| --- | --- | --- |
| 200 | | Paper encrypted, key split and commitments committed in one ledger transaction |
| 400 | `INVALID` | Paper fails validation, the ordering space is below 10^6, a custodian has no public key, or variants cannot be made distinct |
| 400 | `INVALID` | Body is not valid paper JSON |
| 403 | `FORBIDDEN` | Caller did not create the exam |
| 404 | `NOT_FOUND` | No such exam |
| 409 | `STATE` | Exam is not `CREATED` on the ledger, or the start time has passed |
| 409 | `CONFLICT` | Another upload for this exam holds the claim. A claim younger than 2 minutes is treated as in progress. |
| 503 | `LEDGER_UNKNOWN` | The ledger call did not confirm the seal (timeout or network failure). The uploaded data is kept. Refresh the exam before retrying. |

Handling of failures:

- If the ledger rejects the seal with a chaincode error, the PostgreSQL claim and this upload's objects are removed, and the chaincode error is returned.
- If the outcome is unknown, nothing is removed. If the seal did commit, the stored data matches the ledger. If not, the claim becomes stale after 2 minutes, and the next upload attempt on a still-`CREATED` exam removes it.
- A second upload cannot overwrite or delete the data of a winning upload, because object keys are unique per upload.

### 4.9 `GET /api/exams/:id/my-share`

Role `custodian`. Returns the caller's share metadata. The share itself is never returned.

Response 200: `{"x": 1, "commitment": "...", "sealedShareHash": "...", "released": false, "releaseTx": ""}`

| Status | Code | When |
| --- | --- | --- |
| 200 | | Metadata returned |
| 404 | `NOT_FOUND` | The caller holds no share for this exam |

### 4.10 `POST /api/exams/:id/release`

Role `custodian`. The caller releases their own share.

Request: `{"password": "paperseal"}`. The password unwraps the custodian's private key, which opens the sealed share.

Steps, in order:

1. Load the caller's user record. A caller with no custodian key gets 403.
2. Load the caller's sealed share. None gets 404.
3. Fetch the exam's share commitments from the ledger. The SHA-256 of the stored sealed share must equal the on-chain `sealedShareHash` for this custodian. Otherwise the request fails with 500 `INTEGRITY` and nothing is submitted.
4. Unwrap the private key with the password. A wrong password gets 401, and nothing is submitted.
5. Open the sealed box and check the payload's exam ID and custodian ID.
6. Read the exam's start time. If the backend's clock is before it, the attempt is submitted with no share. Otherwise the share and salt are sent as transient data.
7. Submit to the chaincode and return the outcome.

The response status depends on the outcome of the ledger check. The body is the `ReleaseResult`:

```json
{"accepted": false, "outcome": "REJECTED_TIMELOCK", "releasedCount": 0, "k": 2, "status": "SEALED", "txId": "..."}
```

| Outcome | Status | Ledger effect |
| --- | --- | --- |
| `ACCEPTED` | 200 | Share recorded. Status becomes `OPEN` when the threshold is reached. |
| `REJECTED_TIMELOCK` | 423 | Attempt recorded |
| `REJECTED_DUPLICATE` | 409 | Attempt recorded |
| `REJECTED_STATE` | 409 | Attempt recorded |
| `REJECTED_CLOCK_SKEW` | 409 | Attempt recorded |
| `REJECTED_BAD_SHARE` | 422 | Attempt recorded. After the start time, a missing or malformed share, or one that does not match the commitment. |
| `REJECTED_UNAUTHORIZED` | 403 | Attempt recorded |

These rejections are recorded on the ledger. Other failures do not reach the ledger.

| Status | Code | When |
| --- | --- | --- |
| 400 | `INVALID` | Body is not JSON, or the ledger rejects the input |
| 401 | `UNAUTHORIZED` | Wrong password. Nothing is sent to the ledger. |
| 403 | `FORBIDDEN` | Caller has no custodian key |
| 404 | `NOT_FOUND` | No share for the caller in this exam |
| 500 | `INTEGRITY` | Stored sealed share does not match its on-chain hash. Nothing is submitted. |
| 500 | `INTERNAL` | Sealed share cannot be opened, or its exam and custodian fields do not match |

### 4.11 `GET /api/exams/:id/attempts`

Role `board` or `investigator`. Returns every `ReleaseAttempt`, sorted by transaction time.

Response 200: array of `{docType, examId, custodianId, txId, txTime, caller, callerMsp, outcome, detail}`.

| Status | Code | When |
| --- | --- | --- |
| 200 | | List returned |
| 404 | `NOT_FOUND` | No such exam |

### 4.12 `GET /api/exams/:id/variant`

Role `centre`. Reconstructs the key from the released shares, checks it against the ledger, decrypts the centre's variant and records the access.

Response 200:

```json
{
  "variant": {"title": "...", "questions": [{"id": "Q1", "text": "...", "number": 1, "options": [...]}]},
  "verified": {"keyCommitment": true, "ciphertextHash": true},
  "accessTx": "..."
}
```

Steps, in order:

1. Load the exam and check the caller is one of its centres.
2. Fetch the released shares. Fewer than *k* returns 423.
3. Reconstruct *K*. Check it against `keyCommitment`.
4. Fetch the centre's variant commitment and its object key from the database. Check the blob's SHA-256 against `ciphertextHash`.
5. Decrypt with the centre's AAD.
6. Record the access on the ledger. The exam must be `OPEN`.

| Status | Code | When |
| --- | --- | --- |
| 200 | | Variant decrypted and access recorded |
| 403 | `FORBIDDEN` | Caller is not a centre of this exam |
| 404 | `NOT_FOUND` | No such exam |
| 423 | `LOCKED` | Fewer than *k* shares released |
| 500 | `INTEGRITY` | Reconstructed key does not match the commitment; variant commitment missing; ciphertext hash mismatch; or decryption failed |

### 4.13 `POST /api/exams/:id/custody/:centre/handover`

Roles `board`, `courier`, `centre`. Only the current holder can hand over (the ledger enforces this).

Request, which maps to `HandoverInput` without `examId` and `centreId`, which come from the URL:

```json
{"to": "courier1", "location": "Govt Press, Mumbai", "sealNo": "SEAL-centre1", "note": ""}
```

The backend checks the recipient before submitting. `to` must be a registered courier, a registered board user, or the destination centre itself (the `:centre` in the path). Any other recipient gets 400, so a mistyped ID cannot strand the packet.

Response 200: `CustodyEvent` (`seq`, `from`, `fromMsp`, `to`, `location`, `sealNo`, `sealMismatch`, `note`, `txId`, `timestamp`).

| Status | Code | When |
| --- | --- | --- |
| 200 | | Handover recorded |
| 400 | `INVALID` | Body is not JSON, `to` is not an allowed recipient, the centre is not in the exam, or a field is out of range |
| 403 | `FORBIDDEN` | Caller is not the current holder |
| 404 | `NOT_FOUND` | No custody record for this centre |
| 409 | `STATE` | Exam is `CREATED`, or the packet has already been delivered |

### 4.14 `GET /api/exams/:id/custody/:centre`

Roles `board`, `investigator`, `courier`, `centre`. A centre may read only its own custody log.

Response 200: `{"state": {...}, "events": [...]}`. `state` is the current holder, seal number, sequence and delivered flag. `events` is the full handover history.

| Status | Code | When |
| --- | --- | --- |
| 200 | | Custody log returned |
| 403 | `FORBIDDEN` | A centre asks for another centre's log |
| 404 | `NOT_FOUND` | No such exam or custody record |

### 4.15 `POST /api/exams/:id/leak-trace`

Role `investigator`. Attributes a leaked copy to a centre. The request body takes one of two forms.

Form A, a leaked paper (possibly partial):

```json
{"leakedVariant": {"title": "...", "questions": [{"id": "Q4", "number": 3, "options": [{"id": "C"}, {"id": "A"}]}]}}
```

Form B, raw observations:

```json
{"observed": [{"questionId": "Q4", "position": 3, "optionIds": ["C", "A"]}]}
```

Response 200: `TraceResult`:

| Field | Meaning |
| --- | --- |
| `traceId` | `TR-` followed by 12 hex characters |
| `method` | `EXACT`, `BEST_MATCH` or `INCONCLUSIVE` |
| `matchedCentreId` | Centre named, empty if inconclusive |
| `scoreBp` | Score in basis points. 10000 for `EXACT`. |
| `ranking` | Scores for the centres that were compared. For `EXACT` there is one entry, the matched centre with 10000. For `BEST_MATCH` and `INCONCLUSIVE` there is one entry per centre, highest first. |
| `fingerprintHash` | Fingerprint used for the match. Empty if inconclusive. |
| `verifiedOnChain` | `true` only for `EXACT`, when the leaked copy's fingerprint is in the on-chain index. Always `false` for `BEST_MATCH`. |
| `seedConsistent` | `true` for `BEST_MATCH`: the centre's variant, recomputed from its seed, equals its on-chain fingerprint. `false` for other methods. |
| `marginBp` | `BEST_MATCH` only: the score lead over the runner-up, in basis points. With one centre, it equals the score. |
| `observedCount` | Number of questions observed |
| `custodyLog` | Custody log of the matched centre, when one matched |
| `traceTx` | Ledger transaction of the recorded trace |

For `BEST_MATCH`, the backend recomputes the centre's fingerprint from its seed and submits it. The chaincode accepts the record only if it equals the centre's commitment. If the backend's recomputed fingerprint does not match the commitment, the request fails with 500 and nothing is recorded. The scoring is described in [crypto.md, section 7](crypto.md#7-leak-matching-and-scoring).

| Status | Code | When |
| --- | --- | --- |
| 200 | | Trace recorded |
| 400 | `INVALID` | Neither form provided, or observations reference unknown questions or options |
| 409 | `STATE` | No sealed paper for this exam |
| 500 | `INTEGRITY` | A centre's seed cannot be decrypted, or the recomputed fingerprint does not match the commitment. Nothing is recorded. |

### 4.16 `GET /api/exams/:id/leak-traces`

Roles `board`, `investigator`. Returns every `LeakTrace` for the exam, sorted by time.

Response 200: array of `LeakTrace` (`traceId`, `investigator`, `observedHash`, `fingerprintHash`, `matchedCentreId`, `method`, `scoreBp`, `verifiedOnChain`, `txId`, `timestamp`).

### 4.17 `GET /api/exams/:id/audit`

Roles `board`, `investigator`.

Response 200: `{"events": [...], "history": [...]}`. `events` is the audit trail sorted by time. `history` is every committed version of the exam record.

### 4.18 `GET /api/dev/clock` and `POST /api/dev/clock`

Role `board`. Dev mode only. In fabric mode both return 404 `NOT_FOUND`.

`POST` request: `{"advanceSeconds": 3600}`. The value must be 1 to 2592000 (30 days).

Response 200 for both: `{"offsetSeconds": 3600, "ledgerTime": "2026-12-08T11:00:00Z"}`

| Status | Code | When |
| --- | --- | --- |
| 200 | | Clock read or advanced |
| 400 | `INVALID` | `advanceSeconds` out of range |
| 404 | `NOT_FOUND` | Fabric mode |

The offset is saved in PostgreSQL, so it survives a backend restart.

## 5. Static routes

| Path | Served from | Purpose |
| --- | --- | --- |
| `/` | `frontend/` | Dashboard |
| `/sample/...` | `scripts/data/` | Sample paper (`/sample/paper.json`) |

## 6. Release outcome to HTTP mapping

The mapping in `api/handlers.go` is:

| Outcome | HTTP status |
| --- | --- |
| `ACCEPTED` | 200 |
| `REJECTED_TIMELOCK` | 423 |
| `REJECTED_DUPLICATE` | 409 |
| `REJECTED_STATE` | 409 |
| `REJECTED_CLOCK_SKEW` | 409 |
| `REJECTED_BAD_SHARE` | 422 |
| `REJECTED_UNAUTHORIZED` | 403 |
