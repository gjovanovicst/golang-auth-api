-- Breached-password screening (#74).
-- Off by default: applications that do not opt in keep the pre-1.3 behaviour of
-- validating only length/complexity/history/age. The count is the minimum number of
-- breach-corpus occurrences at which a candidate is rejected.

ALTER TABLE applications
    ADD COLUMN IF NOT EXISTS pw_breach_check_enabled BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS pw_breach_min_count INTEGER NOT NULL DEFAULT 1
        CHECK (pw_breach_min_count >= 1 AND pw_breach_min_count <= 1000);

COMMENT ON COLUMN applications.pw_breach_check_enabled IS 'Check new passwords against the Pwned Passwords range API (k-anonymity); off by default';
COMMENT ON COLUMN applications.pw_breach_min_count IS 'Minimum breach-corpus count at which a password is rejected (1..1000)';
