CREATE TABLE IF NOT EXISTS users (
    id               TEXT PRIMARY KEY,
    display_name     TEXT NOT NULL,
    role             TEXT NOT NULL CHECK (role IN ('board','custodian','courier','centre','investigator')),
    msp_id           TEXT NOT NULL,
    password_hash    TEXT NOT NULL,
    box_public       BYTEA,
    box_private_enc  BYTEA,
    kdf_salt         BYTEA,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS exams (
    id          TEXT PRIMARY KEY,
    title       TEXT NOT NULL,
    start_time  TIMESTAMPTZ NOT NULL,
    k           INT NOT NULL,
    n           INT NOT NULL,
    created_by  TEXT NOT NULL REFERENCES users(id),
    create_tx   TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS papers (
    exam_id          TEXT PRIMARY KEY REFERENCES exams(id),
    object_key       TEXT NOT NULL,
    ciphertext_hash  TEXT NOT NULL,
    key_commitment   TEXT NOT NULL,
    skeleton         JSONB NOT NULL,
    question_count   INT NOT NULL,
    seal_tx          TEXT NOT NULL DEFAULT '',
    uploaded_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sealed_shares (
    exam_id       TEXT NOT NULL REFERENCES exams(id),
    custodian_id  TEXT NOT NULL REFERENCES users(id),
    x             SMALLINT NOT NULL,
    sealed        BYTEA NOT NULL,
    sealed_hash   TEXT NOT NULL,
    commitment    TEXT NOT NULL,
    release_tx    TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (exam_id, custodian_id)
);

CREATE TABLE IF NOT EXISTS variants (
    exam_id           TEXT NOT NULL REFERENCES exams(id),
    centre_id         TEXT NOT NULL REFERENCES users(id),
    seed_enc          BYTEA NOT NULL,
    fingerprint_hash  TEXT NOT NULL,
    object_key        TEXT NOT NULL,
    ciphertext_hash   TEXT NOT NULL,
    PRIMARY KEY (exam_id, centre_id)
);

CREATE TABLE IF NOT EXISTS leak_reports (
    id               TEXT PRIMARY KEY,
    exam_id          TEXT NOT NULL REFERENCES exams(id),
    investigator_id  TEXT NOT NULL REFERENCES users(id),
    observed         JSONB NOT NULL,
    result           JSONB NOT NULL,
    trace_tx         TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Dev ledger persistence. Keys are BYTEA because composite keys contain NUL bytes.
CREATE TABLE IF NOT EXISTS ledger_tx (
    seq            BIGSERIAL PRIMARY KEY,
    tx_id          TEXT UNIQUE NOT NULL,
    fn             TEXT NOT NULL,
    creator_id     TEXT NOT NULL,
    creator_msp    TEXT NOT NULL,
    ts             TIMESTAMPTZ NOT NULL,
    event_name     TEXT NOT NULL DEFAULT '',
    event_payload  BYTEA
);
CREATE TABLE IF NOT EXISTS ledger_state (
    key    BYTEA PRIMARY KEY,
    value  BYTEA NOT NULL
);
CREATE TABLE IF NOT EXISTS ledger_history (
    id         BIGSERIAL PRIMARY KEY,
    key        BYTEA NOT NULL,
    tx_id      TEXT NOT NULL,
    ts         TIMESTAMPTZ NOT NULL,
    value      BYTEA,
    is_delete  BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX IF NOT EXISTS ledger_history_key ON ledger_history (key, id);
CREATE TABLE IF NOT EXISTS dev_clock (
    id              INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    offset_seconds  BIGINT NOT NULL DEFAULT 0
);
