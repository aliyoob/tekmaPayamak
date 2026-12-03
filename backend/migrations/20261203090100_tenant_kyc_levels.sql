-- +goose Up
-- KYC levels for the customer portal (docs/customer-panel-plan.md §4):
-- level 0 signup, 1 automatic basic checks, 2 full. A new KYC status
-- 'checking' means automatic inquiries are running. Company and address
-- fields feed invoices. Tenants verified by an admin before levels existed
-- were reviewed with documents, so they count as level 2.
ALTER TABLE tenants ADD COLUMN kyc_level smallint NOT NULL DEFAULT 0 CHECK (kyc_level BETWEEN 0 AND 2);
ALTER TABLE tenants ADD COLUMN legal_name text;
ALTER TABLE tenants ADD COLUMN economic_code text;
ALTER TABLE tenants ADD COLUMN registered_address text;
ALTER TABLE tenants ADD COLUMN postal_code text;
UPDATE tenants SET kyc_level = 2 WHERE kyc_status = 'verified';
-- Verified means level >= 1 from now on.
ALTER TABLE tenants ADD CONSTRAINT tenants_verified_has_level CHECK (kyc_status <> 'verified' OR kyc_level >= 1);

ALTER TABLE tenants DROP CONSTRAINT tenants_kyc_status_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_kyc_status_check
    CHECK (kyc_status IN ('not_submitted', 'checking', 'pending', 'verified', 'rejected'));

-- KYC documents uploaded by customers: more types, a per-document review
-- state and an expiry. uploaded_by is an admin or a customer user id.
ALTER TABLE tenant_kyc_documents DROP CONSTRAINT tenant_kyc_documents_type_check;
ALTER TABLE tenant_kyc_documents ADD CONSTRAINT tenant_kyc_documents_type_check
    CHECK (type IN ('national_card', 'birth_certificate', 'official_gazette', 'company_registration', 'business_license',
                    'selfie', 'liveness_video', 'commitment_letter', 'letterhead_introduction', 'enamad', 'promissory_note', 'other'));
ALTER TABLE tenant_kyc_documents ADD COLUMN status text NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending', 'accepted', 'rejected'));
ALTER TABLE tenant_kyc_documents ADD COLUMN reason text;
ALTER TABLE tenant_kyc_documents ADD COLUMN reviewed_by uuid;
ALTER TABLE tenant_kyc_documents ADD COLUMN reviewed_at timestamptz;
ALTER TABLE tenant_kyc_documents ADD COLUMN expires_at timestamptz;
UPDATE tenant_kyc_documents d SET status = 'accepted'
    FROM tenants t WHERE t.id = d.tenant_id AND t.kyc_status = 'verified';

-- +goose Down
ALTER TABLE tenant_kyc_documents DROP COLUMN expires_at;
ALTER TABLE tenant_kyc_documents DROP COLUMN reviewed_at;
ALTER TABLE tenant_kyc_documents DROP COLUMN reviewed_by;
ALTER TABLE tenant_kyc_documents DROP COLUMN reason;
ALTER TABLE tenant_kyc_documents DROP COLUMN status;
DELETE FROM tenant_kyc_documents WHERE type IN ('selfie', 'liveness_video', 'commitment_letter', 'letterhead_introduction', 'enamad', 'promissory_note');
ALTER TABLE tenant_kyc_documents DROP CONSTRAINT tenant_kyc_documents_type_check;
ALTER TABLE tenant_kyc_documents ADD CONSTRAINT tenant_kyc_documents_type_check
    CHECK (type IN ('national_card', 'birth_certificate', 'official_gazette', 'company_registration', 'business_license', 'other'));
UPDATE tenants SET kyc_status = 'pending' WHERE kyc_status = 'checking';
ALTER TABLE tenants DROP CONSTRAINT tenants_kyc_status_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_kyc_status_check
    CHECK (kyc_status IN ('not_submitted', 'pending', 'verified', 'rejected'));
ALTER TABLE tenants DROP CONSTRAINT tenants_verified_has_level;
ALTER TABLE tenants DROP COLUMN postal_code;
ALTER TABLE tenants DROP COLUMN registered_address;
ALTER TABLE tenants DROP COLUMN economic_code;
ALTER TABLE tenants DROP COLUMN legal_name;
ALTER TABLE tenants DROP COLUMN kyc_level;
