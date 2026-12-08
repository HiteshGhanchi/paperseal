# PaperSeal Cryptography

This document describes each cryptographic mechanism in the backend (`backend/internal/pcrypto` and `backend/internal/variant`) and the on-chain values it produces. The chaincode never performs decryption. It only checks hashes, commitments and fingerprints.

## 1. Overview

```mermaid
flowchart LR
    K["K: random 256-bit paper key"] --> M["master.psl<br/>AES-256-GCM(K, paper)"]
    K --> V["variant.psl per centre<br/>AES-256-GCM(K, variant paper)"]
    K --> SPLIT["Shamir split, k of n"]
    SPLIT --> S1["share 1 + salt 1"]
    SPLIT --> S2["share 2 + salt 2"]
    SPLIT --> SN["share n + salt n"]
    S1 --> BOX1["sealed box to custodian 1<br/>X25519 + XSalsa20-Poly1305"]
    S2 --> BOX2["sealed box to custodian 2"]
    SN --> BOXN["sealed box to custodian n"]
    K --> KC["keyCommitment = sha256('paperseal/key/v1' ‖ K)"]
    S1 --> SC1["commitment = sha256(share ‖ salt)"]
    SEED["seed per centre, 32 random bytes"] --> ORDER["variant order<br/>HMAC-SHA256 stream + Fisher-Yates"]
    ORDER --> FP["fingerprint = sha256('PSFP1' canonical text)"]
    SEED --> SEEDENC["seed_enc = AES-256-GCM(master key, seed)"]
```

| Mechanism | Primitive | Where it is used |
| --- | --- | --- |
| Paper and variant encryption | AES-256-GCM | `pcrypto.Seal`, `pcrypto.Open` |
| Key commitment | SHA-256 | `pcrypto.KeyCommitment` |
| Key splitting | Shamir over GF(2^8) | `pcrypto.Split`, `pcrypto.Combine` |
| Share delivery | X25519 anonymous sealed boxes (NaCl `box.SealAnonymous`) | `pcrypto.SealTo`, `pcrypto.OpenSealed` |
| Private-key wrapping | Argon2id, then NaCl `secretbox` | `pcrypto.WrapPrivateKey`, `pcrypto.UnwrapPrivateKey` |
| Share commitment | SHA-256 | `core.ShareCommitmentHash` |
| Variant order | HMAC-SHA256 counter stream, Fisher-Yates | `variant.NewDRBG`, `variant.Generate` |
| Fingerprint | SHA-256 over canonical text | `variant.FingerprintHash` |
| Seed encryption | AES-256-GCM under the backend master key | `service.seedAAD`, `pcrypto.Seal` |
| Login passwords | bcrypt, cost 10 | `api/auth.go`, `seed/seed.go` |
| JWT | HMAC-SHA256 (HS256), 8-hour default TTL | `api/auth.go`, `api/router.go` |

## 2. AES-256-GCM blobs

### Format

Every encrypted object uses the same layout, produced by `pcrypto.Seal`.

| Offset | Length | Field |
| --- | --- | --- |
| 0 | 4 bytes | Magic `PSL1` (ASCII) |
| 4 | 12 bytes | Nonce, random per blob from `crypto/rand` |
| 16 | `len(plaintext)` | AES-256-GCM ciphertext |
| 16 + `len(plaintext)` | 16 bytes | GCM tag |

The overhead is 32 bytes. `pcrypto.Open` first checks the length and the magic, then decrypts and verifies the tag. Errors are `malformed blob` or `authentication failed`. The key must be exactly 32 bytes.

### Associated data

The AAD binds each ciphertext to its exam and its role in the exam.

| Object | AAD string | Where it is stored |
| --- | --- | --- |
| Master paper | `paperseal/v1\|<examId>\|master` | MinIO `exams/<examId>/<uploadId>/master.psl` |
| Centre variant | `paperseal/v1\|<examId>\|variant:<centreId>` | MinIO `exams/<examId>/<uploadId>/variants/<centreId>.psl` |

`uploadId` is 12 random hex characters, drawn for each upload. The object keys are stored in PostgreSQL, so a retried or concurrent upload never overwrites another upload's objects. The AAD does not include the upload ID. An object copied from one upload to another's key still decrypts, but the on-chain ciphertext hash rejects it.
| Seed (encrypted under the master key) | `paperseal/seed/v1\|<examId>\|<centreId>` | PostgreSQL `variants.seed_enc` |

Because of the AAD, a valid variant blob copied to another centre's object name fails authentication. The on-chain ciphertext hash rejects the same swap before decryption is attempted.

The magic bytes are not part of the AAD. An altered magic makes `Open` fail its format check.

### Where each blob's hash is used

| Blob | Hash on the ledger | Checked by |
| --- | --- | --- |
| `master.psl` | `Exam.paperHash` (SHA-256 of the blob) | Written at seal. No code path reads the master blob back, so this hash is not checked by the current code. |
| `variants/<centre>.psl` | `VariantCommitment.ciphertextHash` | `DecryptVariant`, before decryption |

## 3. Paper key *K* and key commitment

- *K* is 32 random bytes from `crypto/rand`. It is created in `UploadPaper` and zeroed when the request finishes. It is never stored.
- `KeyCommitment(K) = hex(sha256("paperseal/key/v1" ‖ K))`. It is on-chain as `Exam.keyCommitment`.
- The commitment is not salted. This is safe because *K* is a uniformly random 256-bit value, so the commitment gives no useful way to guess it.
- `DecryptVariant` checks the reconstructed key against this commitment before decrypting anything. A wrong key or a bad set of shares therefore fails with `INTEGRITY`.

## 4. Shamir secret sharing over GF(2^8)

### Field

- The field is GF(2^8) with reduction polynomial `0x11B` (x⁸ + x⁴ + x³ + x + 1, the AES polynomial).
- The generator is `0x03`. Log and exponent tables are built at start-up.
- Addition and subtraction are XOR.

### Split

`Split(secret, n, k)` requires `2 ≤ k ≤ n ≤ 255`. For each byte of *K*:

1. The constant term is that byte of *K*.
2. The other `k − 1` coefficients are random bytes.
3. The polynomial is evaluated at `x = 1 … n` by Horner's method.

Each share is `y₀ ‖ y₁ ‖ … ‖ y₃₁ ‖ x`. For a 32-byte key, a share is 33 bytes, and its last byte is the share index `x`. The backend uses `x = i + 1` for the *i*-th custodian in the exam's custodian list.

### Combine

`Combine` uses Lagrange interpolation at `x = 0` over every share it is given. It rejects fewer than two shares, mismatched lengths, zero or duplicate `x` values. With fewer than *k* shares it returns an unrelated value, so the key commitment check is what decides whether reconstruction worked.

### Properties

- Any *k* shares reconstruct *K*.
- Any fewer than *k* shares reveal nothing about *K*. This is the information-theoretic property of Shamir's scheme.
- The chaincode requires `2 ≤ k ≤ n` and at most 16 custodians.

## 5. Share commitments and sealed shares

### Commitment

For custodian *i* at seal time:

- `salt_i` is 16 random bytes.
- `commitment_i = hex(sha256(share_i ‖ salt_i))`, where `share_i` is the 33-byte share.
- The chaincode stores `commitment_i` in `SHARE`, and `ReleaseShare` checks the released share against it.

### Sealed box

The share payload is JSON:

```json
{"v":1,"examId":"EXAM-1","custodianId":"custodian1","x":1,"share":"<hex>","salt":"<hex>"}
```

The payload is encrypted with `box.SealAnonymous` from `golang.org/x/crypto/nacl/box` to the custodian's X25519 public key. This is an anonymous sender construction: an ephemeral key pair is created for each box and the box uses XSalsa20-Poly1305. The stored `sealedShareHash = sha256(sealed box bytes)` is on-chain.

Before unsealing, the release path checks that the SHA-256 of the stored sealed box equals the on-chain `sealedShareHash` for that custodian. A mismatch fails with 500 `INTEGRITY`, and the box is not opened. After unsealing, the service checks that `examId` and `custodianId` in the payload match the request.

## 6. Custodian keys and password wrapping

Each custodian has an X25519 key pair, created by `seed/seed.go` at start-up for the demo users. The private key is wrapped with the custodian's password:

| Step | Detail |
| --- | --- |
| Salt | 16 random bytes, stored in `users.kdf_salt` |
| Key derivation | Argon2id with time 3, memory 64 MiB (65536 KiB), 4 threads, 32-byte output (`pcrypto.KDFParams`) |
| Wrapping | NaCl `secretbox` (XSalsa20-Poly1305) with a random 24-byte nonce |
| Stored value | `users.box_private_enc = nonce ‖ secretbox`. `users.box_public` holds the public key. |

At release, the password the custodian enters unwraps the private key in the backend, and the backend opens the sealed box. The password passes through the backend.

The demo password is `paperseal` for every account. Anyone who can read the database can run an offline guess against the wrapped key. The chaincode check and the threshold still apply, but a production system would need a strong password policy.

## 7. Leak matching and scoring

### 7.1 Variant order

Each centre has a 32-byte seed. Its variant order is derived in `backend/internal/variant/drbg.go` and `permute.go`.

**The stream.** `DRBG` is an HMAC-SHA256 counter-mode stream. It is not the NIST SP 800-90A HMAC_DRBG state machine. For a label *L*:

```
block_i = HMAC-SHA256(key = seed, message = L ‖ 0x00 ‖ uint64_be(i))     for i = 0, 1, 2, …
```

The blocks are concatenated.

**Uniform integers.** `Uniform(n)` reads 8 bytes as a big-endian `uint64` and accepts the value only if it is below the largest multiple of `n` that fits in 64 bits. The accepted value is `v mod n`. Rejection sampling removes modulo bias.

**Shuffle.** Fisher-Yates runs from the last index down to 1. At each step it picks `j = Uniform(i + 1)` and swaps positions `i` and `j`.

**Labels.**

| Shuffle | Label | Input |
| --- | --- | --- |
| Question order | `paperseal/v1/questions` | The skeleton's questions in master order |
| Option order for question *q* | `paperseal/v1/options/<q>` | That question's option IDs in master order |

`variant.Generate(skeleton, seed)` returns the ordering. `variant.Apply(paper, ordering)` renders the centre's paper and numbers the questions from 1.

### 7.2 Canonical fingerprint

```
PSFP1\n
<qid-in-variant-order>:<opt1>,<opt2>,...\n        one line per question, in variant order
...
```

`FingerprintHash = hex(sha256(canonical text))`. Only IDs and their order appear in the canonical text. Question and option text does not.

### 7.3 Why the fingerprint is unsalted

The code comment gives the reason. An unsalted hash lets anyone who holds a complete leaked copy check it directly against the on-chain hashes, with no secret needed. The number of possible orderings is the question count factorial, multiplied by the option-count factorial of every question.

The upload path enforces a floor of 10^6 possible orderings (`log10` of that count must be at least 6), and rejects smaller papers with 400. The floor keeps the centres' fingerprints distinct, because seeds are re-drawn when a fingerprint collides. It is not a defence against enumeration. A space of 10^6 orderings can be tested with about a million hash computations, so an attacker who knows the paper structure can enumerate the orders of a paper at the floor and test each hash. Papers well above the floor have a much larger space. The current code does not defend against enumeration of papers near the floor (threat-model L11).

### 7.4 Observations

A leaked copy becomes observations (`variant.Observed`):

| Field | Meaning |
| --- | --- |
| `questionId` | ID of the question |
| `position` | Printed number (1-based). 0 means unknown. |
| `optionIds` | Printed option order. Empty means unknown. |

For a leaked paper, `position` comes from `number` if present. If the paper has every question and no numbers, the position is the array index plus one. `variant.Validate` rejects unknown question or option IDs, duplicate questions, and positions outside `0 … n`.

### 7.5 Exact match

`ExactOrdering` succeeds only when every question has a known position, the positions are unique and cover `1 … n`, and each option list has the full length. The resulting ordering is hashed and looked up in the `FPIDX` index. If the hash is found, the method is `EXACT`, the score is 10000 basis points (100%), and `verifiedOnChain` is true.

### 7.6 Partial match score

`variant.Score(observations, candidate)` returns a score in basis points (0 to 10000). It is a weighted mean of the components that have data:

| Component | Weight | Definition |
| --- | --- | --- |
| `pos` | 1 | Fraction of observations with a known position where the candidate has the same position for that question |
| `pair` | 1 | Fraction of observed question pairs that appear in the same relative order in the candidate. Pairs use observed order, or position order when every observation has a position. Requires at least two observations. |
| `opt` | 2 | Mean, over observations with an option list, of the fraction of option slots that match the candidate, counting from the first slot to the shorter list's length |

`score = int( Σ(weight × component) / Σ(weight of available components) × 10000 )`. If no component has data, the score is not available and counts as 0 in ranking.

### 7.7 Ranking and the best-match decision

`variant.Rank` scores every centre and sorts by score (highest first), with ties broken by centre ID in ascending order. The best match is conclusive only when both thresholds hold:

| Threshold | Constant | Value | Meaning |
| --- | --- | --- | --- |
| Minimum score | `MinScoreBP` | 6000 | The top score is at least 60% |
| Minimum margin | `MinMarginBP` | 1000 | The top score exceeds the second-highest by at least 10 points. This check is skipped when there is only one centre. |

If the best match is conclusive, the backend recomputes that centre's fingerprint from its seed. The method is `BEST_MATCH`. The recomputed fingerprint must equal the committed one (`seedConsistent` is true). If it does not, the request fails with 500 `INTEGRITY` and nothing is recorded. The chaincode also requires the fingerprint to equal the commitment, and it always stores `verifiedOnChain` as `false` for `BEST_MATCH`. The API result reports `verifiedOnChain` only for `EXACT`. `marginBp` reports the score lead over the runner-up. If the thresholds fail, the method is `INCONCLUSIVE`, and the fingerprint and centre fields are blank.

The on-chain check does not recompute the score. See [threat-model.md](threat-model.md).

### 7.8 Decision flow

```mermaid
flowchart TD
    OBS["Observations from leaked copy"] --> FULL{"Complete copy?<br/>every position and full option list"}
    FULL -- yes --> IDX["Hash canonical order,<br/>look up FPIDX"]
    IDX -- found --> EX["EXACT, 100%, verified"]
    IDX -- not found --> SC
    FULL -- no --> SC["Decrypt every seed,<br/>recompute each variant order,<br/>Score each centre"]
    SC --> TH{"Top at least 60%<br/>and lead at least 10 points?"}
    TH -- yes --> BM["BEST_MATCH: recompute winner's fingerprint,<br/>must equal commitment, else INTEGRITY"]
    TH -- no --> INC["INCONCLUSIVE"]
```
