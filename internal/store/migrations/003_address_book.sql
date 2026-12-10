-- Per-user address book of IP/MAC targets for self-service applications.
CREATE TABLE address_book (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    itcode       TEXT NOT NULL,
    target_type  TEXT NOT NULL CHECK (target_type IN ('ip','mac')),
    target_value TEXT NOT NULL,
    label        TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    UNIQUE (itcode, target_type, target_value)
);
CREATE INDEX address_book_itcode ON address_book(itcode);

-- Plaintext kept so admins can view the token again; '' for older tokens.
ALTER TABLE client_tokens ADD COLUMN token_plain TEXT NOT NULL DEFAULT '';
