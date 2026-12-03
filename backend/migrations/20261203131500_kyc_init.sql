-- +goose Up
-- Customer KYC (internal/kyc, docs/customer-panel-plan.md §4.7). National
-- codes, birth dates, postal codes, addresses and raw provider answers are
-- encrypted with platform/secretbox (*_enc columns); national codes are
-- searched by a keyed hash (HMAC-SHA256 with the key in kyc_secrets), never
-- stored in clear. The tenant's level and status stay in tenants
-- (kyc_level, kyc_status); these tables hold how they were reached.

-- Module secrets, encrypted with secretbox: 'hash_key' is the HMAC key of
-- the national code hashes, created on first use and never rotated (the
-- hashes must stay comparable).
CREATE TABLE kyc_secrets (
    name        text PRIMARY KEY,
    value_enc   text        NOT NULL,
    created_at  timestamptz NOT NULL
);

-- People and companies checked for an account. Each submission is a new
-- row; the profile points at the current ones (older rows are
-- 'superseded' and kept as history).
CREATE TABLE kyc_subjects (
    id                      uuid PRIMARY KEY,
    tenant_id               uuid        NOT NULL REFERENCES tenants (id),
    kind                    text        NOT NULL CHECK (kind IN ('person', 'company')),
    -- holder = the individual account's owner, representative = the person
    -- acting for a company account, company = the company itself.
    role                    text        NOT NULL CHECK (role IN ('holder', 'representative', 'company')),
    status                  text        NOT NULL CHECK (status IN ('checking', 'verified', 'pending', 'rejected', 'superseded')),
    reason                  text,
    -- Keyed hash of what was submitted (cache key of the checks).
    input_hash              text        NOT NULL,
    -- person
    national_code_hash      text,
    national_code_enc       text,
    national_code_masked    text,
    birth_date_enc          text,
    full_name               text,
    mobile                  text,
    postal_code_enc         text,
    address_enc             text,
    -- company (registry data is public)
    company_national_id     text,
    company_name            text,
    registration_number     text,
    company_status          text CHECK (company_status IN ('active', 'dissolved', 'liquidating', 'unknown')),
    economic_code           text,
    registered_address      text,
    registered_postal_code  text,
    signatory_hashes        text[],
    signatory_match         boolean,
    check_attempts          integer     NOT NULL DEFAULT 0,
    verified_at             timestamptz,
    created_by              uuid,
    created_at              timestamptz NOT NULL,
    updated_at              timestamptz NOT NULL,
    CHECK ((kind = 'person') = (role <> 'company'))
);

CREATE INDEX kyc_subjects_tenant_idx ON kyc_subjects (tenant_id, created_at DESC);
CREATE INDEX kyc_subjects_code_idx ON kyc_subjects (national_code_hash, created_at DESC) WHERE national_code_hash IS NOT NULL;
CREATE INDEX kyc_subjects_checking_idx ON kyc_subjects (updated_at) WHERE status = 'checking';

-- One row per account that started KYC: the current subjects and the
-- level-2 progress (liveness, commitment, review request, four-eyes).
CREATE TABLE kyc_profiles (
    tenant_id              uuid PRIMARY KEY REFERENCES tenants (id),
    person_id              uuid REFERENCES kyc_subjects (id),
    company_id             uuid REFERENCES kyc_subjects (id),
    liveness_passed_at     timestamptz,
    liveness_session_id    uuid,
    commitment_version     text,
    commitment_signed_at   timestamptz,
    commitment_consent_id  uuid,
    -- Set while the customer's case waits for an admin (submitKycReview);
    -- review_level is the level asked for.
    review_requested_at    timestamptz,
    review_level           smallint CHECK (review_level BETWEEN 1 AND 2),
    -- Four-eyes of company level 2: the first admin's approval.
    first_approval_by      uuid,
    first_approval_name    text,
    first_approval_at      timestamptz,
    -- Last rejection or failed check shown to the customer until resubmitted.
    reason                 text,
    -- When the case last changed state (queue waiting time).
    state_changed_at       timestamptz NOT NULL,
    updated_at             timestamptz NOT NULL
);

CREATE INDEX kyc_profiles_review_idx ON kyc_profiles (review_requested_at) WHERE review_requested_at IS NOT NULL;

-- Every inquiry (and cache hit): kind, provider, keyed input hash, outcome,
-- reason and cost (plan §4.6). result_enc is the part of the answer the
-- flow needs (reused by the 24h cache); raw_enc the provider's raw answer,
-- purged after 90 days.
CREATE TABLE kyc_checks (
    id           uuid PRIMARY KEY,
    tenant_id    uuid        NOT NULL REFERENCES tenants (id),
    subject_id   uuid REFERENCES kyc_subjects (id),
    kind         text        NOT NULL CHECK (kind IN ('civil_registry', 'shahkar', 'legal_entity', 'signatory', 'postal', 'iban', 'liveness')),
    provider     text        NOT NULL,
    input_hash   text        NOT NULL,
    outcome      text        NOT NULL CHECK (outcome IN ('pass', 'fail', 'review', 'error')),
    reason       text,
    error_code   text,
    cost         bigint      NOT NULL DEFAULT 0 CHECK (cost >= 0),
    cached_from  uuid,
    result_enc   text,
    raw_enc      text,
    created_at   timestamptz NOT NULL
);

CREATE INDEX kyc_checks_subject_idx ON kyc_checks (subject_id, created_at);
CREATE INDEX kyc_checks_cache_idx ON kyc_checks (kind, input_hash, created_at DESC) WHERE outcome IN ('pass', 'fail') AND cached_from IS NULL;
CREATE INDEX kyc_checks_tenant_idx ON kyc_checks (tenant_id, kind, created_at DESC);
CREATE INDEX kyc_checks_raw_idx ON kyc_checks (created_at) WHERE raw_enc IS NOT NULL;

-- Versioned consents: the inquiry consent before each check and the
-- commitment letter signed with a one-time code (plan §4.10).
CREATE TABLE kyc_consents (
    id                uuid PRIMARY KEY,
    tenant_id         uuid        NOT NULL REFERENCES tenants (id),
    user_id           uuid,
    kind              text        NOT NULL CHECK (kind IN ('inquiry', 'company_inquiry', 'commitment')),
    version           text        NOT NULL,
    text_sha256       text        NOT NULL,
    ip                text,
    user_agent        text,
    otp_challenge_id  uuid,
    created_at        timestamptz NOT NULL
);

CREATE INDEX kyc_consents_tenant_idx ON kyc_consents (tenant_id, created_at DESC);
CREATE INDEX kyc_consents_ip_idx ON kyc_consents (ip, created_at DESC) WHERE ip IS NOT NULL;

-- Admin decisions (admin_id is attribution only, like other modules).
CREATE TABLE kyc_reviews (
    id          uuid PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id),
    admin_id    uuid,
    admin_name  text,
    decision    text        NOT NULL CHECK (decision IN ('approve', 'reject', 'first_approval')),
    level       smallint CHECK (level BETWEEN 1 AND 2),
    reason      text,
    note        text,
    created_at  timestamptz NOT NULL
);

CREATE INDEX kyc_reviews_tenant_idx ON kyc_reviews (tenant_id, created_at DESC);

-- Liveness sessions and their recording (bytea, at most 10 MiB; moves to
-- platform/blobstore with the documents later).
CREATE TABLE kyc_liveness_sessions (
    id            uuid PRIMARY KEY,
    tenant_id     uuid        NOT NULL REFERENCES tenants (id),
    subject_id    uuid        NOT NULL REFERENCES kyc_subjects (id),
    provider      text        NOT NULL,
    provider_ref  text        NOT NULL,
    phrase        text        NOT NULL,
    status        text        NOT NULL CHECK (status IN ('started', 'passed', 'failed', 'expired')),
    reason        text,
    content_type  text CHECK (content_type IN ('video/webm', 'video/mp4', 'image/jpeg', 'image/png')),
    size          bigint,
    media         bytea,
    expires_at    timestamptz NOT NULL,
    created_by    uuid,
    created_at    timestamptz NOT NULL,
    completed_at  timestamptz
);

CREATE INDEX kyc_liveness_sessions_tenant_idx ON kyc_liveness_sessions (tenant_id, created_at DESC);

-- +goose Down
DROP TABLE kyc_liveness_sessions;
DROP TABLE kyc_reviews;
DROP TABLE kyc_consents;
DROP TABLE kyc_checks;
DROP TABLE kyc_profiles;
DROP TABLE kyc_subjects;
DROP TABLE kyc_secrets;
