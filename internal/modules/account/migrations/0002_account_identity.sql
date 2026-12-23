-- Stable public account id and account-level login metadata.
--
-- account_id is the opaque device/account UUID used by the client headers;
-- cid is the numeric, user-visible account id that the official client reads
-- from account.cid. Keeping both avoids leaking the UUID in game payloads and
-- lets a future cloud deployment move UUIDs or bind multiple platforms.
ALTER TABLE accounts ADD COLUMN cid INTEGER;
ALTER TABLE accounts ADD COLUMN platform TEXT NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN last_login_ms INTEGER NOT NULL DEFAULT 0;
UPDATE accounts SET cid = rowid WHERE cid IS NULL OR cid = 0;
CREATE UNIQUE INDEX IF NOT EXISTS idx_accounts_cid ON accounts (cid);
