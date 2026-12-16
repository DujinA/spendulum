-- Effective-dated budget target versions. User-owned tables carry user_id (ADR 0009).

-- +goose Up
CREATE TABLE budget_target_versions (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category_id uuid NOT NULL,
    start_month date NOT NULL CHECK (extract(day FROM start_month) = 1),
    -- Both are null in a "no target" version.
    amount bigint CHECK (amount >= 0),
    currency char(3),
    CHECK ((amount IS NULL) = (currency IS NULL)),
    PRIMARY KEY (user_id, category_id, start_month),
    -- The cascade lets the previous image, which knows no targets, still delete an unused category (ADR 0008).
    FOREIGN KEY (user_id, category_id) REFERENCES categories (user_id, id) ON DELETE CASCADE
);
