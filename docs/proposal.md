# Project Proposal

## Topic

**PaperSeal: Leak-Proof and Forensically Traceable Examination Paper Distribution using Threshold Time-Locked Release and Per-Centre Variant Fingerprinting on Hyperledger Fabric**

## Abstract

PaperSeal is a permissioned blockchain system that protects high-stakes examination question papers from the moment they are set until the exam begins, and makes any leak traceable to its source. The paper is encrypted with AES-256-GCM and stored off-chain in encrypted object storage. The decryption key is never held by a single party: it is split with Shamir's Secret Sharing into *n* shares, each sealed to one independent custodian organisation (examination board, testing agency, independent observers), and any *k* of them are needed to reconstruct it. A Hyperledger Fabric chaincode enforces a time-lock: it rejects every key-share release submitted before the scheduled exam start time. Early opening becomes impossible without collusion of *k* custodians, and any attempt is recorded on the ledger.

To make leaks traceable, PaperSeal generates a unique variant of the paper for every exam centre by deterministically permuting question order and option order from a secret per-centre seed. Before the exam, the SHA-256 hash of each variant's canonical fingerprint (its question/option ordering) is committed on-chain; the seeds themselves stay secret. If a paper surfaces on social media before the exam, an investigator enters the observed question/option order, the system recomputes the fingerprint and matches it against the committed hashes to identify the centre whose variant leaked. That centre's on-chain chain-of-custody log, made up of signed handovers from the press to the courier to the centre strongroom, then narrows down who held it and when.

A Go backend built on the Fiber framework connects the Fabric network to PostgreSQL (application data) and MinIO (encrypted paper storage), and a web dashboard drives the full lifecycle: paper upload, key splitting, variant commitment, custody handovers, time-locked share release, decryption at the centre, and leak tracing. The project is delivered with chaincode and cryptography unit tests, an architecture diagram, a prototype demonstration and a project report.

## Justification

Question-paper leaks are a recurring national problem in India. In 2024, irregularities in NEET-UG affected over 24 lakh candidates and led to Supreme Court proceedings and the cancellation of UGC-NET. Over the last decade, state recruitment and board examinations have been cancelled repeatedly after papers leaked. Each incident disrupts lakhs of students, wastes public money on re-examinations, and erodes trust in the system. Today's process depends on trusting every individual in a long physical chain (setter, printing press, courier, treasury, centre superintendent). It has two structural weaknesses. First, a single insider with access can open the paper early. Second, once a leak occurs, there is usually no reliable evidence of where it originated, so investigations take months and accountability is rare.

PaperSeal applies blockchain where those weaknesses actually lie: between multiple organisations that do not fully trust each other.

1. **No single point of trust:** k-of-n threshold secret sharing means no individual, not even the examination board, can decrypt the paper alone.
2. **Enforced, auditable time-lock:** the release rule is in chaincode endorsed by several organisations, so no one can quietly bypass it, and every release attempt (successful or rejected) is permanently recorded.
3. **Pre-committed forensic evidence:** variant fingerprints are committed on an immutable ledger *before* the exam, so a leaked copy can be matched to its centre with evidence that cannot later be altered or disputed.
4. **Tamper-evident chain of custody:** every handover is a signed ledger transaction, replacing paper registers that can be back-dated.

The paper itself never touches the blockchain. It stays encrypted off-chain, and only hashes, commitments and access events are recorded. This keeps the system private and scalable while using Hyperledger Fabric's permissioned model, endorsement policies and immutable audit trail for the trust guarantees. As far as we are aware, no existing exam-security product combines threshold time-locked release with on-chain forensic traceability of leaks. That makes PaperSeal both novel and directly relevant to a real, high-impact public problem. The same design also extends to other time-sensitive confidential documents, such as sealed tenders, budget papers and court judgments.
