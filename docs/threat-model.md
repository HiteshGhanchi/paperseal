# PaperSeal Threat Model

This document lists what PaperSeal protects, who it defends against, how each threat is handled in the code, and what is still open. Mitigations name the code that implements them. Limitations are listed as they are, with no claim that they are handled.

## 1. Assets

| ID | Asset | Why it matters | Where it lives |
| --- | --- | --- | --- |
| A1 | Paper plaintext (master and each variant) | Leaking it before the exam is the core harm | Only in memory during upload and decryption. Ciphertext in MinIO. |
| A2 | Paper key *K* | Decrypts every object for an exam | Never stored. Exists in memory during upload and during centre decryption. |
| A3 | Key shares | Any *k* of them reconstruct *K* | Sealed to custodians in PostgreSQL. Plaintext in the release record after an accepted release. |
| A4 | Variant seeds | Reproduce every centre's variant order | PostgreSQL, encrypted under the backend master key |
| A5 | Commitments (paper hash, key commitment, share commitments, variant fingerprints, ciphertext hashes) | Integrity anchors. Not secret. | Ledger |
| A6 | Custody records | Show who held a packet, and when | Ledger |
| A7 | Release attempts and audit trail | Evidence of insider attempts | Ledger |
| A8 | Leak evidence (trace records) | Attribution for an investigation | Ledger, plus the leak report in PostgreSQL |
| A9 | Exam participation | Which custodians and centres belong to which exam | Ledger. Visible only to participants and to board, investigator and courier. |

## 2. Actors and trust assumptions

| Actor | Role in the system | Trust assumption |
| --- | --- | --- |
| Examination board (`board1`) | Creates the exam, uploads the paper, hands over packets | Trusted to set up the exam. It is also a possible insider, so it cannot act alone on a release. |
| Custodians (`custodian1–3`) | Each holds one share | Each may be an insider. Any *k* together can open the paper. |
| Courier (`courier1`) | Moves the sealed packet | Possible insider. Handovers are signed and seal numbers are checked. |
| Centres (`centre1–3`) | Receive a variant and open it at start | Possible insider. Each centre's variant is unique and traceable. |
| Investigator (`investigator1`) | Traces leaked copies | Trusted to file correct traces, but its claims are checked where possible. |
| Backend operator | Runs the API and holds the master key and Fabric keys in this prototype | Trusted. See limitations L1, L2 and L7. |
| Fabric peers of Org1 and Org2 | Endorse and commit transactions | The AND policy needs endorsements from both organisations, and both must return the same result. The time-lock therefore holds unless both organisations' peers act dishonestly together, or the clocks of the endorsing peers are wrong (see T3 and L6). |
| Database and object-store administrators | Can read and write PostgreSQL and MinIO | Not trusted for integrity. Hashes on the ledger detect changes to paper objects. The sealed-share hash is checked before release. |
| External leaker | Publishes a copy of the paper | Adversary in the threat model |

## 3. Threats and mitigations

### 3.1 Insider opening the paper early

| ID | Threat | Mitigation | Code | Residual risk |
| --- | --- | --- | --- | --- |
| T1 | A custodian, board member or courier tries to open the paper before the start time | The chaincode rejects any release before the start time and commits the attempt as `REJECTED_TIMELOCK`. The backend sends early attempts with no share, so no peer of either organisation receives the share before start. An attempt with a wrong share before the start time still returns `REJECTED_TIMELOCK`. | `chaincode/core/release.go`, `backend/internal/service/release.go`, tests `TestEarlyBadShareStillReportsTimelock` and `TestEarlyAttemptNeedsNoShare` | See T3, L4 and L5 |
| T2 | One custodian tries to open the paper alone | The threshold is *k* ≥ 2, and any fewer than *k* shares reveal nothing about *K*. A custodian also needs their own password to unseal their share. | `pcrypto/shamir.go`, `service/release.go` | Collusion of *k* custodians (L4) |
| T3 | A custodian forges the transaction timestamp to pass the time-lock early, or a release is forward-dated | The time-lock needs both the transaction time and the endorsing peer's clock to be at or after the start time. A forward-dated transaction therefore gets nothing from the 5-minute skew window. A transaction time more than 5 minutes from the peer clock is rejected with `REJECTED_CLOCK_SKEW`. | `core/release.go` (`MaxClockSkew`, the time-lock branch); test `TestForwardDatedReleaseStillTimelocked` | With accurate clocks the early window is closed. If an endorsing peer's clock runs ahead of real time by δ, a release can be accepted up to δ before the start time (L6). |
| T4 | The early-release attempts are hidden or deleted | Every attempt that reaches the policy checks is committed to the ledger as an `ATTEMPT` and an `AUDIT` record. The Fabric ledger is append-only. | `core/release.go`, `core/audit.go` | The dev ledger is stored in PostgreSQL and is not tamper-evident (L13). |

### 3.2 Forged or tampered records

| ID | Threat | Mitigation | Code | Residual risk |
| --- | --- | --- | --- | --- |
| T5 | Ciphertext in MinIO is tampered with | Each variant's ciphertext hash is on the ledger. `DecryptVariant` checks it before decrypting, and AES-GCM rejects any modified ciphertext. | `service/release.go` (`DecryptVariant`), `pcrypto/aead.go` | The master object is never read, so no code path checks it (L9). |
| T6 | Two centres' variant objects are swapped | The AAD includes the centre ID, and the on-chain hash is per centre. Either check rejects the swapped blob. | `service/seal.go`, `pcrypto/aead.go` | None known |
| T7 | Seeds are changed or swapped in the database after sealing | Seeds are encrypted with AAD that names the exam and centre, so a swapped seed fails authentication. A changed seed produces a different fingerprint. A `BEST_MATCH` is returned only when the recomputed fingerprint equals the committed one. Otherwise the request fails with 500 `INTEGRITY` and nothing is recorded. | `service/service.go` (`seedAAD`), `service/leak.go` | Someone with the master key can re-encrypt seeds, but the fingerprint check still catches a wrong seed. |
| T8 | A sealed share is replaced in the database | Before unsealing, the service checks the SHA-256 of the stored sealed share against the on-chain `sealedShareHash`. A replaced share fails with 500 `INTEGRITY`, and nothing is submitted. At the chaincode, a share that does not match the commitment gives `REJECTED_BAD_SHARE`. | `service/release.go`, `core/release.go` | The on-chain sealed-share hash is only as trustworthy as the ledger, which both organisations endorse. The backend checks its stored copy against that hash, but it does not check the hash's origin. |
| T9 | A user submits a release for another custodian, or a member of the other organisation presents the same custodian ID | The API allows only the custodian role, and the password unwraps only that user's key. The chaincode records `REJECTED_UNAUTHORIZED` unless the caller is the named custodian, and the caller's MSP equals the MSP recorded for that custodian when the exam was created. | `api/router.go`, `core/release.go`, `core/exam.go` (`CustodianMSPs`) | A compromise of the backend, which holds the demo users' Fabric keys, bypasses this (L7). |
| T10 | A custodian releases twice to inflate the count | `REJECTED_DUPLICATE` is recorded and the count does not change. | `core/release.go` | None known |
| T11 | A courier substitutes the seal on a packet | A changed seal number sets `sealMismatch`. The custody log shows it, and the UI flags it. | `core/custody.go`, `frontend/app.js` | A holder can type any seal number, and nothing checks it physically (L10). |
| T12 | An investigator falsely accuses a centre | For `EXACT`, the chaincode looks up the fingerprint itself and rejects a centre that does not match it. For `BEST_MATCH`, the chaincode requires the fingerprint to equal the named centre's commitment, and always records `verifiedOnChain` as `false`. An accusation therefore cannot be presented as verified unless it is an exact match. | `core/trace.go` | The score is not checked on-chain. A direct ledger writer can record any score with the committed fingerprint (L8). |
| T13 | A centre denies it had the paper | Each centre's handovers and its decryption are recorded (`ACCESS`, `HANDOVER`), and the custody log is shown for a traced copy. An access with the packet not delivered to the centre is recorded with `CUSTODY_NOT_DELIVERED` in the audit detail. | `core/custody.go`, `core/access.go` | The access record shows that a centre opened the paper, not what it did with it. |
| T14 | Custody timestamps are backdated | Handovers are signed by the holder's identity, the holder must match the current holder, and the sequence number must follow the previous one. History is append-only on Fabric. | `core/custody.go` | Timestamps are client-supplied and are not checked against the peer clock. Order comes from sequence and commit order (L10). |
| T15 | A custodian or centre reads exams it does not take part in | The chaincode lets custodians and centres view only exams whose lists contain their ID. Reads of other exams are rejected with `FORBIDDEN`, and lists are filtered. Board, investigator and courier see all exams. | `core/access.go` (`canView`), `core/exam.go` | Board, investigator and courier see every exam by design. |
| T16 | A recipient outside the custody chain receives a packet, or a mistyped recipient ID strands it | The backend accepts a handover only to a registered courier, a registered board user, or the destination centre itself. | `service/service.go` (`Handover`) | The chaincode checks only the ID format, so a direct chaincode call can name any well-formed ID (L10). |

### 3.3 Leak attribution

| ID | Threat | Mitigation | Code |
| --- | --- | --- | --- |
| T17 | A full leaked copy is used to attribute the wrong centre | The exact match is checked against the on-chain index, and the centre must match. | `core/trace.go`, `variant/match.go` |
| T18 | A partial leaked copy is attributed too readily | The best match needs a score of at least 60% and a lead of at least 10 points over the next centre. Otherwise the result is `INCONCLUSIVE`. | `variant/match.go` (`MinScoreBP`, `MinMarginBP`) |
| T19 | Fingerprints are enumerated to find a centre's order | Papers with fewer than 10^6 possible orderings are rejected, which keeps the centres' fingerprints distinct. This is a floor against collisions, not a defence against enumeration. An attacker can test a space of 10^6 orderings cheaply, so the unsalted fingerprint remains enumerable for papers near the floor (L11). | `service/seal.go` (`minOrderingLog10`), `variant/fingerprint.go` |

### 3.4 Concurrency and failure handling

| ID | Threat | Mitigation | Code | Residual risk |
| --- | --- | --- | --- | --- |
| T20 | Two uploads for the same exam overwrite or delete each other's objects | Object keys include a per-upload ID. The `papers` row is committed as a claim before the ledger call, so a second upload gets 409 `CONFLICT`. A claim younger than 2 minutes is treated as in progress. | `service/seal.go`, `store/models.go` (`InsertSealed`) | None known |
| T21 | A ledger timeout leaves off-chain data that does not match the ledger | Off-chain data is removed only on a definite chaincode rejection. On an unknown outcome, the data is kept and the response is 503 `LEDGER_UNKNOWN`. A claim with no ledger record is cleared after 2 minutes, on a retry while the exam is still `CREATED`. | `service/seal.go` (`UploadPaper`, `clearStaleClaim`) | Leftover data from an unknown outcome stays until the next retry (L14) |
| T22 | An exam row exists in PostgreSQL without a ledger exam | `CreateExam` inserts the row first, and deletes it only on a definite chaincode rejection. | `service/service.go` (`CreateExam`) | On an unknown outcome the row is kept, which can leave a row with no ledger exam (L14) |

## 4. Trust boundary diagram

```mermaid
flowchart LR
    subgraph Trusted_for_confidentiality["Trusted for paper confidentiality before start"]
        BE["Backend operator<br/>sees K at upload"]
    end
    subgraph Integrity_anchor["Integrity anchor (ledger)"]
        CC["Chaincode<br/>time-lock, commitments,<br/>fingerprint index, audit"]
        PEERS["Endorsing peers<br/>Org1 and Org2"]
    end
    subgraph Untrusted_storage["Untrusted storage"]
        PG[("PostgreSQL<br/>sealed shares, encrypted seeds, object keys")]
        MIN[("MinIO<br/>ciphertext")]
    end
    BE --> PG
    BE --> MIN
    BE --> PEERS
    PEERS --> CC
```

## 5. Limitations

These are the known limitations of the current design and prototype. They are stated plainly.

| ID | Limitation | Effect |
| --- | --- | --- |
| L1 | The backend sees *K* at upload and the plaintext share at each release | A malicious or compromised backend can read the paper before the start time. |
| L2 | The master key decrypts every variant seed, so whoever runs the backend can derive every centre's variant | The backend operator can compute every centre's variant order. |
| L3 | After the threshold is reached, the accepted release records hold the shares and salts in ledger state. Any channel member who can read the ledger (both organisations) can reconstruct *K*. | After start, *K* is effectively public to the channel. Paper confidentiality after start then depends on access to MinIO. |
| L4 | *k* custodians who collude can reconstruct *K* off-chain before the start time, using the shares they unsealed | The time-lock is enforced only inside the chaincode. Collusion of *k* custodians bypasses it. |
| L5 | After the start time, endorsing peers receive the share as transient data, including for rejected attempts | Both organisations' peers see each share when it is submitted after start, even if the attempt is rejected. Before start, no share is sent. The share is not written to a block for a rejected attempt. |
| L6 | The time-lock depends on the endorsing peers' clocks. Dev mode sets peer time equal to transaction time, so the clock check never sees a difference. | Dev mode cannot show clock-skew rejections, and a peer whose clock runs ahead of real time lets a release be accepted up to that lead before start. A production deployment needs synchronised clocks. |
| L7 | In this prototype the backend holds the Fabric signing keys of every demo user (`network/identities/`) and submits on their behalf | A compromised backend can act as any user, including any custodian, subject to the MSP binding on each custodian. |
| L8 | Leak scores and rankings are computed off-chain. The chaincode records the score as submitted and cannot recompute it. `seedConsistent` and `marginBp` are returned by the API and are not stored on the ledger. | The chain proves what was recorded, and that a `BEST_MATCH` fingerprint equals the committed one. It does not prove the score is correct. |
| L9 | `master.psl` is written and its hash is committed, but no code path reads it back | Changes to that object are not detected by the current code. The sealed-share hash is checked before release (T8). |
| L10 | Timestamps on handovers, access records, leak traces and the seal are the client-supplied transaction timestamps, with no peer-clock check. The seal number is a free-text string. The chaincode accepts any well-formed recipient ID, and only the backend checks that the recipient is an allowed role. | Custody timing and seal numbers are as accurate as the submitting client. Order is established by sequence numbers and commit order. A direct chaincode caller can name an unexpected recipient. |
| L11 | The fingerprint hash is unsalted, and the minimum ordering space of 10^6 is a floor against collisions, not a defence against enumeration | An attacker who knows the paper's structure can enumerate the possible orders of a paper near the floor and test each hash. |
| L12 | Built-in development values are used in dev mode. They are the password `paperseal` for every demo account, the JWT and master-key defaults in `config/config.go`, and the fixed MinIO and PostgreSQL credentials in `config/config.go` and `deploy/docker-compose.yml`. In dev mode the backend logs a warning when it uses built-in secrets. Outside dev mode, `PS_JWT_SECRET` and `PS_MASTER_KEY` are required. | The demo credentials are public with the repository. The MinIO and PostgreSQL defaults are used in every mode unless they are overridden. These values must be replaced before any real use. |
| L13 | The dev ledger is stored in PostgreSQL and is not tamper-evident | A database administrator can change the dev ledger. Only Fabric mode provides the ledger's guarantees. |
| L14 | An unknown ledger outcome during upload or exam creation keeps the off-chain data | Until the next retry, a claim or exam row may exist with no ledger record. The data is cleared by a retry on a still-`CREATED` exam (uploads) or by a retry that finds the row (creation). |

## 6. Future work

These are ideas for later work. None of them is implemented in this code.

| Idea | Addresses | Notes |
| --- | --- | --- |
| Private data collections | L3, L5 | Keep shares in a collection visible only to the custodian's organisation, so they stay off the shared channel state. |
| Threshold decryption in custodian clients | L1, L2, L7 | Each custodian's client would produce a partial decryption, so the backend would never see *K* or a plaintext share. |
| Zero-knowledge proofs | L8, L10 | Prove that a leaked copy matches a committed fingerprint, or that a score is correct, without revealing the seeds. |
