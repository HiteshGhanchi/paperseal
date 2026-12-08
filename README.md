# PaperSeal

PaperSeal is a permissioned Hyperledger Fabric system that protects examination question papers from the moment they are set until the exam starts, and makes any leak traceable to the centre it came from. The paper is encrypted with AES-256-GCM and stored off-chain. Its key is split with Shamir secret sharing so that any *k* of *n* custodians must cooperate to open it, and a chaincode time-lock rejects every key-share release submitted before the exam start time. Each centre receives its own variant of the paper, whose question and option order is derived from a secret seed. The fingerprint of each variant is committed on-chain before the exam, so a leaked copy, even a partial one, can be matched back to a centre.

## Key features

- **Threshold key custody.** The paper key is split *k*-of-*n* among custodians with Shamir's scheme over GF(2^8). Each share is sealed to one custodian's X25519 key.
- **Organisation-bound custodians.** Each custodian is bound to the organisation they are registered in when the exam is created. A release from the other organisation, even with the same custodian ID, is recorded as unauthorised.
- **Enforced time-lock.** `ReleaseShare` before the start time is rejected by the chaincode, and the rejected attempt is committed to the ledger.
- **Every attempt on the ledger.** Accepted and rejected release attempts, handovers, paper accesses, leak traces and exam creation are all recorded in an audit trail.
- **Per-centre variants.** Question order and option order are permuted with a per-centre seed. Only the fingerprint hash and the ciphertext hash are committed on-chain.
- **Leak tracing.** A complete leaked copy is matched exactly through an on-chain fingerprint index. A partial copy is scored against every centre's variant, and a conclusive best match is checked against its committed fingerprint.
- **Signed chain of custody.** Every handover of a centre's sealed packet is a ledger transaction signed by the current holder. A changed seal number is flagged.
- **Two ledger modes.** The `dev` mode runs the same chaincode business logic in-process against PostgreSQL, so the whole system runs on a laptop. The `fabric` mode uses a two-organisation Fabric test network with an AND endorsement policy.
- **Web dashboard.** One dashboard covers every role: board, custodian, courier, centre and investigator.

## Architecture

```mermaid
flowchart LR
    UI["Web dashboard<br/>(frontend/)"]
    subgraph Backend["Go backend (Fiber REST API)"]
        API["api<br/>auth, routes"]
        SVC["service<br/>seal, release, decrypt, trace"]
        CRYPTO["pcrypto + variant<br/>AES-GCM, Shamir, X25519, permutations"]
        API --> SVC --> CRYPTO
    end
    PG[("PostgreSQL<br/>users, papers, shares, seeds")]
    MINIO[("MinIO<br/>encrypted paper objects")]
    subgraph Ledger["Trust layer"]
        DEV["dev ledger<br/>chaincode core + Postgres"]
        FAB["Fabric Gateway client"]
        subgraph Net["Fabric network: Org1MSP, Org2MSP"]
            CC["paperseal chaincode"]
        end
        FAB --> CC
    end
    UI -->|"HTTP JSON"| API
    SVC --> PG
    SVC --> MINIO
    SVC -->|"PS_MODE=dev"| DEV
    SVC -->|"PS_MODE=fabric"| FAB
```

The paper never touches the ledger. The ledger holds commitments, release records, custody events and audit entries. See [docs/architecture.md](docs/architecture.md) for the layers, sequence diagrams and network design.

## Tech stack

| Area | Technology |
| --- | --- |
| Ledger | Hyperledger Fabric 2.5 (test network, Go chaincode, `fabric-contract-api-go` v2, `fabric-gateway` v1.7) |
| Backend | Go 1.22, Fiber v2, `pgx` v5, `minio-go` v7, `golang-jwt` v5 |
| Storage | PostgreSQL 16, MinIO |
| Cryptography | AES-256-GCM, Shamir over GF(2^8), X25519 sealed boxes, Argon2id, SHA-256, HMAC-SHA256 |
| Frontend | Static HTML, Alpine.js, hand-written CSS; Alpine and the fonts (Big Shoulders, Atkinson Hyperlegible) are vendored under `frontend/vendor/` |
| Tooling | GNU Make, Docker Compose, Bash |

## Repository layout

```
docs/                    Proposal and documentation (this folder)
chaincode/
  core/                  Business rules, no Fabric imports
    memstate/            In-memory Stub used by the dev ledger and tests
  contract/              Fabric contract wrapper (transient data, Fabric stub)
  main.go                Chaincode entry point
backend/
  cmd/paperseal/         Backend entry point
  internal/
    api/                 REST routes, JWT auth, error mapping, integration test
    service/             Seal, release, decrypt and leak-trace workflows
    ledger/dev/          Dev ledger (core logic + Postgres persistence)
    ledger/fabric/       Fabric ledger (Fabric Gateway client)
    pcrypto/             AES-GCM, Shamir, sealed boxes, key wrapping, commitments
    variant/             Seeded permutations, fingerprints, leak matching
    store/               PostgreSQL access and migrations
    blob/                MinIO object store
    seed/                Demo users
frontend/                Web dashboard
deploy/                  docker-compose for PostgreSQL and MinIO
network/scripts/         Fabric test network install, up, deploy, enrol, down
scripts/                 e2e-demo.sh and the sample paper (scripts/data/paper.json)
Makefile                 All developer entry points (run `make help`)
```

## Quick start (dev ledger)

Prerequisites: Go 1.22, Docker, docker-compose. `make e2e` also needs `curl` and `jq`.

```sh
make dev-up          # start PostgreSQL (host port 5433) and MinIO (ports 9000, 9001)
make run             # run the backend with the dev ledger on :8080
```

Dev mode uses built-in development secrets and logs a warning. Set `PS_JWT_SECRET` and `PS_MASTER_KEY` for any other use. See [api.md](docs/api.md), section 1.

Open http://localhost:8080 and sign in as any demo user. Every demo account uses the password `paperseal`:

| User | Role | Organisation |
| --- | --- | --- |
| `board1` | board | Org1MSP |
| `custodian1`, `custodian2`, `custodian3` | custodian | Org1MSP, Org2MSP, Org2MSP |
| `courier1` | courier | Org1MSP |
| `centre1`, `centre2`, `centre3` | centre | Org1MSP |
| `investigator1` | investigator | Org2MSP |

To run the whole story from the command line, start the backend in one terminal and run this in another:

```sh
make e2e
```

## Testing

```sh
make test              # chaincode unit tests, plus backend crypto, variant and ledger tests
make test-integration  # REST API tests against PostgreSQL (needs make dev-up)
make vet               # go vet for both modules
```

The integration tests use the `integration` build tag. Each test setup creates a temporary PostgreSQL schema and drops it on cleanup.

## Running on real Fabric

This runs the two-organisation Fabric test network, with Certificate Authorities, and the chaincode with an endorsement policy of `AND('Org1MSP.peer','Org2MSP.peer')`.

```sh
make fabric-install   # downloads Fabric 2.5 binaries and Docker images (about 1.5 GB) into ~/fabric-samples
make dev-up           # the backend still needs PostgreSQL and MinIO in fabric mode
make fabric-up        # start the network with CAs and create mychannel
make fabric-deploy    # package, install, approve and commit the paperseal chaincode
make fabric-enroll    # register users with role and pid attributes, write network/identities/
export PS_JWT_SECRET=...   # at least 32 bytes; required outside dev mode
export PS_MASTER_KEY=...   # 64 hex characters; required outside dev mode
make run-fabric       # run the backend against Fabric
make e2e              # in another terminal; waits for the exam start time (FABRIC_LEAD, default 90 s)
make fabric-down      # tear down the network and remove network/identities/
```

## Documentation

| Document | Contents |
| --- | --- |
| [docs/proposal.md](docs/proposal.md) | Topic, abstract and justification |
| [docs/architecture.md](docs/architecture.md) | Layers, component diagram, sequence diagrams, state machine, network design |
| [docs/chaincode.md](docs/chaincode.md) | Ledger key schema, data structures, every function, release outcomes, access matrix |
| [docs/crypto.md](docs/crypto.md) | Blob format, key commitment, Shamir, sealed boxes, variants, fingerprints, leak scoring |
| [docs/api.md](docs/api.md) | Every REST endpoint with roles, requests, responses and status codes |
| [docs/threat-model.md](docs/threat-model.md) | Assets, actors, threats, mitigations and limitations |
| [docs/demo.md](docs/demo.md) | Presenter script for the web UI, the CLI demo and resetting data |

## Team

Team: \<Member 1\>, \<Member 2\>

Blockchain Technology Mini Project — SPIT Mumbai
