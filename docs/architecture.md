# PaperSeal Architecture

This document describes how PaperSeal is put together: which parts are trusted, how the code is split, the main workflows, the exam lifecycle and the Fabric network design. Business rules are in [chaincode.md](chaincode.md), cryptography in [crypto.md](crypto.md), and the REST surface in [api.md](api.md).

## 1. Layers

PaperSeal has two storage layers with different trust levels.

| Layer | Components | What it holds | Trust assumption |
| --- | --- | --- | --- |
| Presentation | `frontend/` (Alpine.js, served by the backend at `/`) | Nothing persistent. The JWT is kept in `localStorage`. | None. It only calls the REST API. |
| API and workflow | `backend/internal/api`, `backend/internal/service` | Request handling, JWT checks, orchestration of encryption, commitments and ledger calls | Trusted to encrypt and to submit correct transactions. It sees the key *K* at upload and plaintext shares at release. |
| Off-chain storage | PostgreSQL (`store`), MinIO (`blob`) | Users and password hashes, sealed shares, encrypted seeds, object keys for each upload, leak reports, encrypted paper objects | Not trusted for integrity. Paper objects are pinned by hashes on the ledger. Sealed shares are checked against their on-chain hash before release. |
| Trust layer | Fabric chaincode, or the dev ledger that runs the same `core` code | Exam record, share and variant commitments, fingerprint index, custody events, release attempts and records, access records, leak traces, audit trail | Integrity comes from endorsement by both organisations (Fabric) or from the database (dev mode, which is not tamper-evident). |

The Fabric trust layer holds commitments and records, never paper content or seeds. PostgreSQL holds the encrypted seeds, the sealed shares and the object keys, and MinIO holds the encrypted paper objects.

### What goes where

| Data | On-chain (Fabric state) | PostgreSQL | MinIO |
| --- | --- | --- | --- |
| Paper plaintext | No | No | No |
| Paper key *K* | No (only `keyCommitment`) | No | No |
| Master ciphertext `exams/<examId>/<uploadId>/master.psl` | Hash only (`paperHash`) | Object key, hash, key commitment, skeleton | Yes |
| Centre variant ciphertext `exams/<examId>/<uploadId>/variants/<centre>.psl` | Hash only | Object key, hash, fingerprint, encrypted seed | Yes |
| Variant seed | No | Encrypted under the backend master key | No |
| Custodian share | Commitment `sha256(share‖salt)` and sealed-share hash | Sealed to the custodian's X25519 key | No |
| Released share and salt | Yes, after the time-lock is passed | `release_tx` only | No |
| Custody, attempts, access, leak traces, audit | Yes | Leak reports mirror the investigator's input and result | No |

## 2. Component diagram

```mermaid
flowchart TB
    subgraph Browser
        UI["frontend/index.html + app.js"]
    end

    subgraph Backend["backend (Go, Fiber)"]
        direction TB
        RT["api/router.go<br/>routes, role middleware"]
        AU["api/auth.go<br/>JWT HS256, bcrypt login"]
        SV["service<br/>UploadPaper, ReleaseShare,<br/>DecryptVariant, TraceLeak"]
        PC["pcrypto<br/>AES-GCM, Shamir, sealed boxes, Argon2id"]
        VA["variant<br/>HMAC-SHA256 stream, Fisher-Yates,<br/>fingerprint, Score, Rank"]
        LI["ledger.Ledger interface"]
        ST["store<br/>pgx queries, migrations"]
        BL["blob<br/>MinIO client"]
        RT --> AU
        RT --> SV
        SV --> PC
        SV --> VA
        SV --> LI
        SV --> ST
        SV --> BL
    end

    subgraph LedgerImpl["ledger implementations"]
        DEVL["ledger/dev<br/>runs core on memstate,<br/>persists to Postgres"]
        FABL["ledger/fabric<br/>Fabric Gateway client,<br/>one connection per user"]
    end

    subgraph Core["chaincode/core (no Fabric imports)"]
        CORE["exam, release, custody,<br/>trace, audit, access, validate"]
    end

    subgraph FabricNet["Fabric network (2 orgs, orderer, CAs)"]
        CC["paperseal chaincode<br/>contract/ wraps core/"]
        PEER1["peer0.org1<br/>Org1MSP"]
        PEER2["peer0.org2<br/>Org2MSP"]
    end

    PG[("PostgreSQL 16")]
    MIN[("MinIO")]

    UI -->|"HTTP JSON + Bearer token"| RT
    LI --> DEVL
    LI --> FABL
    DEVL --> CORE
    FABL --> PEER1
    FABL --> PEER2
    PEER1 --- CC
    PEER2 --- CC
    CC --> CORE
    ST --> PG
    BL --> MIN
    DEVL --> PG
```

## 3. Why the core is Fabric-independent

The business rules live in `chaincode/core`. That package has no Fabric imports. It reaches the ledger only through the `core.Stub` interface, which has `GetState`, `PutState`, composite-key helpers, range queries, history, transaction ID and time, caller identity, and events.

Two implementations of `Stub` run the same code:

| Environment | Stub | Notes |
| --- | --- | --- |
| Fabric chaincode | `chaincode/contract/fabricstub.go` | Wraps the Fabric transaction context. `PeerTime()` is the endorsing peer's `time.Now()`. |
| Dev ledger | `chaincode/core/memstate` used by `backend/internal/ledger/dev` | Map-backed state with Fabric-like semantics. Reads see committed state only. |

The dev ledger's `run` function mirrors Fabric's commit-on-success behaviour:

1. A mutex serialises all transactions.
2. A simulated transaction runs the core function against a `memstate.Tx`.
3. For a query, the result is returned and nothing is persisted.
4. For a write, if the function returns an error, nothing is persisted. Otherwise, the transaction's writes, its chaincode event and a `ledger_tx` row are saved in one PostgreSQL transaction, and only then applied to memory.

Two consequences of the dev ledger matter for the demo and the threat model:

- It sets `PeerTime` equal to the transaction time, so the clock checks in `ReleaseShare` never see a difference in dev mode. The time-lock still applies to the transaction time.
- It can be advanced with `POST /api/dev/clock`, so the time-lock can be shown without waiting. The offset is persisted in the `dev_clock` table.

## 4. Sequence diagrams

### 4a. Seal and upload

The board uploads the paper once, while the exam is still `CREATED` on the ledger. The key *K* exists only in memory during the request. Each upload gets its own object keys, and the database row is committed as a claim before the ledger is called.

```mermaid
sequenceDiagram
    autonumber
    actor B as Board (browser)
    participant API as API
    participant S as service.UploadPaper
    participant P as pcrypto / variant
    participant M as MinIO
    participant DB as PostgreSQL
    participant L as Ledger (Fabric or dev)

    B->>API: POST /api/exams/:id/paper
    API->>S: UploadPaper(user, examID, paper)
    S->>S: validate paper, ordering space at least 10^6, exam CREATED, before start
    S->>S: clear stale claim (older than 2 minutes) or reject with 409
    S->>P: K = random 32 bytes, uploadId = random 6 bytes
    S->>P: master = Seal(K, paper JSON, AAD "master")
    S->>M: put exams/ID/uploadId/master.psl
    loop each centre
        S->>P: seed = random 32 bytes, order = Generate(skeleton, seed), redraw on collision
        S->>P: variant = Seal(K, Apply(paper, order), AAD "variant:centre")
        S->>M: put exams/ID/uploadId/variants/centre.psl
        S->>P: seedEnc = Seal(masterKey, seed, seed AAD)
        S->>S: fingerprint = sha256(canonical(order))
    end
    S->>P: shares = Split(K, n, k), seal each share to its custodian
    S->>DB: insert papers, sealed_shares, variants (the claim, committed)
    S->>L: SealExam (one transaction with all commitments)
    alt committed
        L-->>S: txId
        S->>DB: set seal_tx
        S-->>API: 200 SealResult
    else definite chaincode rejection
        L-->>S: PSERR error
        S->>DB: delete the claim rows
        S->>M: delete this upload's objects
        S-->>API: error (for example 403, 409, 400)
    else unknown outcome (timeout, network)
        L-->>S: non-PSERR error
        Note over S,DB: data is kept; a retry after the stale window clears it
        S-->>API: 503 LEDGER_UNKNOWN
    end
    S->>S: zero K and shares
```

### 4b. Share release with the time-lock branch

Each custodian submits their own share. The password unwraps their private key in the backend, and the backend checks the stored sealed share against its on-chain hash before unsealing it. Before the start time, the attempt is submitted without the share.

```mermaid
sequenceDiagram
    autonumber
    actor C as Custodian (browser)
    participant API as API
    participant S as service.ReleaseShare
    participant DB as PostgreSQL
    participant L as Chaincode ReleaseShare

    C->>API: POST /api/exams/:id/release {password}
    API->>S: ReleaseShare(user, examID, password)
    S->>DB: load sealed share and private-key wrapper
    S->>L: GetShareCommitments
    alt stored sealed share hash differs from on-chain hash
        S-->>API: 500 INTEGRITY (nothing submitted)
    else hash matches
        alt wrong password
            S-->>API: 401 UNAUTHORIZED (nothing submitted)
        else password correct
            alt backend clock before start
                S->>L: ReleaseShare with empty share and salt
            else backend clock at or after start
                S->>L: ReleaseShare with share and salt as transient data
            end
            L->>L: checks in order, time-lock checked before share inspection
            alt before start (transaction time or peer clock)
                L-->>S: REJECTED_TIMELOCK (attempt and audit committed)
            else after start, share malformed or wrong
                L-->>S: REJECTED_BAD_SHARE (attempt committed)
            else after start, share matches
                L-->>S: ACCEPTED (release record with share and salt written)
                S->>DB: set release_tx
            end
            S-->>API: ReleaseResult
            API-->>C: 200, or 423, 409, 422, 403 by outcome
        end
    end
```

The full check order and outcome table are in [chaincode.md, section 6](chaincode.md#6-releaseshare-outcomes).

### 4c. Centre decrypts its variant

```mermaid
sequenceDiagram
    autonumber
    actor Cn as Centre (browser)
    participant S as service.DecryptVariant
    participant DB as PostgreSQL
    participant L as Ledger
    participant M as MinIO

    Cn->>S: GET /api/exams/:id/variant
    S->>L: GetExam, confirm centre is in exam
    S->>L: GetReleasedShares
    alt fewer than k shares released
        S-->>Cn: 423 LOCKED
    else k or more released
        S->>S: K = Combine(released shares)
        S->>S: check sha256("paperseal/key/v1" || K) equals keyCommitment
        alt mismatch
            S-->>Cn: 500 INTEGRITY
        end
        S->>L: GetVariantCommitments (own centre only)
        S->>DB: read the variant object key for this centre
        S->>M: get the variant object
        S->>S: check sha256(blob) equals ciphertextHash on ledger
        S->>S: AES-GCM open with AAD "variant:centre"
        S->>L: LogPaperAccess (exam must be OPEN)
        S-->>Cn: 200 variant, verified flags, accessTx
    end
```

### 4d. Leak trace: exact versus best match

```mermaid
sequenceDiagram
    autonumber
    actor I as Investigator (browser)
    participant S as service.TraceLeak
    participant DB as PostgreSQL
    participant L as Ledger

    I->>S: POST /api/exams/:id/leak-trace (leaked copy or observations)
    S->>S: parse observations, validate against skeleton
    alt complete copy: every position and full option list known
        S->>S: fingerprint = sha256(canonical(observed order))
        S->>L: FindVariantByFingerprint
        alt fingerprint found in on-chain index
            Note over S: method EXACT, score 100%, verifiedOnChain true
        else not found
            Note over S: fall through to best match
        end
    end
    opt method is not EXACT
        S->>DB: load every centre's encrypted seed
        S->>S: decrypt seeds, recompute each variant order
        S->>S: Score each centre (position 1, pair 1, option 2)
        alt top score at least 60% and lead at least 10 points
            S->>S: method BEST_MATCH, fingerprint of winner, margin
            S->>L: GetVariantCommitments
            alt recomputed fingerprint differs from commitment
                S-->>I: 500 INTEGRITY (nothing recorded)
            end
        else
            Note over S: method INCONCLUSIVE
        end
    end
    S->>L: RecordLeakTrace (EXACT checked by index, BEST_MATCH fingerprint checked against commitment)
    S->>L: GetCustodyLog for the matched centre
    S->>DB: insert leak report
    S-->>I: 200 TraceResult with ranking, seedConsistent, marginBp, custody log
```

The matching rules and scoring formula are in [crypto.md, section 7](crypto.md#7-leak-matching-and-scoring).

## 5. Exam state machine

```mermaid
stateDiagram-v2
    [*] --> CREATED: CreateExam (board)
    CREATED --> SEALED: SealExam (creator, before start time)
    SEALED --> OPEN: ReleaseShare accepted, releasedCount reaches k (after start time)
    OPEN --> OPEN: further accepted releases are counted
```

| Status | Allowed transactions |
| --- | --- |
| `CREATED` | `CreateExam`, `SealExam` (creator only, before start time), reads |
| `SEALED` | `Handover`, `ReleaseShare` (accepted only after start time), reads. `RecordLeakTrace` is also allowed, because it only needs the exam to be past `CREATED`. |
| `OPEN` | `Handover`, `ReleaseShare`, `LogPaperAccess` (centres), `RecordLeakTrace`, reads |

Notes on the transitions:

- `OPEN` is entered only when the accepted release count equals *k*. A custodian who releases after that is still accepted and counted, and the status stays `OPEN`.
- `SealExam` is one-shot. A second seal is rejected with `STATE`.
- In `CREATED`, a `ReleaseShare` attempt by the named custodian with the recorded MSP is recorded as `REJECTED_STATE`. Attempts by other callers are recorded as `REJECTED_UNAUTHORIZED` first, because that check runs earlier.

## 6. Network design

The Fabric network is the one from the Fabric test-network sample, with two organisations, an orderer and a Fabric CA per organisation.

| Item | Value | Source |
| --- | --- | --- |
| Organisations | `Org1MSP` (peer `peer0.org1.example.com`, port 7051, CA on 7054) and `Org2MSP` (peer `peer0.org2.example.com`, port 9051, CA on 8054) | `network/scripts/enroll-users.sh` |
| Channel | `mychannel` (override with `CHANNEL`) | `network/scripts/env.sh`, `up.sh` |
| Chaincode | `paperseal`, language Go, version 1.0, sequence 1 | `network/scripts/deploy-cc.sh` |
| Endorsement policy | `AND('Org1MSP.peer','Org2MSP.peer')` | `network/scripts/deploy-cc.sh` |
| Fabric and CA versions | Fabric 2.5.16, CA 1.5.23 | `network/scripts/env.sh` |

```mermaid
flowchart LR
    subgraph Org1MSP
        P1["peer0.org1<br/>endorses and commits"]
        CA1["Fabric CA org1"]
        U1["board1, custodian1, courier1<br/>centre1, centre2, centre3"]
    end
    subgraph Org2MSP
        P2["peer0.org2<br/>endorses and commits"]
        CA2["Fabric CA org2"]
        U2["custodian2, custodian3<br/>investigator1"]
    end
    ORD["Orderer<br/>(channel mychannel)"]
    P1 --- ORD
    P2 --- ORD
    CA1 -. "enrols users with role and pid attributes" .-> U1
    CA2 -. "enrols users with role and pid attributes" .-> U2
```

### Roles to MSP mapping

Each chaincode call checks that the caller's role is allowed for the caller's MSP (`chaincode/core/access.go`). A role that is not allowed for an MSP is rejected with `FORBIDDEN`.

| Role | Allowed MSPs | Demo identities |
| --- | --- | --- |
| `board` | Org1MSP | `board1` |
| `custodian` | Org1MSP, Org2MSP | `custodian1` (Org1), `custodian2`, `custodian3` (Org2) |
| `courier` | Org1MSP | `courier1` |
| `centre` | Org1MSP | `centre1`, `centre2`, `centre3` |
| `investigator` | Org1MSP, Org2MSP | `investigator1` (Org2) |

Each user is enrolled with two attributes embedded in the certificate: `role` and `pid` (the user ID). The chaincode reads both through `GetAttributeValue`.

### Custodian organisation binding

When an exam is created, the backend records the organisation of each custodian in the exam (`custodianMsps`). A custodian's release is accepted only from that organisation. This stops a member of one organisation from releasing as a custodian whose ID exists in the other organisation.

### Why AND endorsement

Each organisation's peer runs the chaincode independently. A release decision is final only when both peers return the same read and write sets. The decision uses the peer's own clock. The detail text of every rejection is deterministic, so honest peers do not disagree on the write set. One organisation cannot approve an early release alone.

### Transient data for shares

`ReleaseShare` receives the share and salt as Fabric transient data (`share` and `salt` keys). The query arguments are only the exam ID and custodian ID. Transient data is not written to the block.

The backend sends early attempts without the share, which means empty transient values. Early attempts are therefore recorded as `REJECTED_TIMELOCK` without any peer receiving the share. After the start time, the share is sent, and endorsing peers see it even when the attempt is rejected (see [threat-model.md](threat-model.md), L5). An accepted release writes the share and salt into the release record, so after the threshold is reached they become part of ledger state.

### Request context and timeouts

Every Fabric call takes the HTTP request context. Cancelling a request stops the backend waiting for endorsement, submission or commit status. The commit-status wait is capped at one minute. A chaincode rejection comes back as an error whose text contains the `PSERR|CODE|msg` string. Any other failure is treated as an unknown outcome (see section 4a).

### Off-chain services in Fabric mode

The backend still needs PostgreSQL and MinIO in Fabric mode. `make dev-up` starts both. The backend does not treat Fabric as a store for paper content.

In this prototype, the backend holds each demo user's Fabric signing key from `network/identities/<user>/key.pem` and submits transactions on their behalf. A production deployment would have each user sign in their own client.
