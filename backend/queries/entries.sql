-- name: CreateEntry :exec
INSERT INTO entries (id, user_id, kind, amount, currency, category_id, vendor_id, entry_date, note, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: Entry :one
SELECT e.id, e.kind, e.amount, e.currency, e.category_id, c.name AS category_name, e.vendor_id, v.name AS vendor_name,
    e.entry_date, e.note, e.created_at
FROM entries e
JOIN categories c ON c.user_id = e.user_id AND c.id = e.category_id
LEFT JOIN vendors v ON v.user_id = e.user_id AND v.id = e.vendor_id
WHERE e.user_id = $1 AND e.id = $2 AND e.deleted_at IS NULL;

-- An absent cursor or filter matches every entry. EntryDayTotals repeats this filter; change both together.
-- name: Entries :many
SELECT e.id, e.kind, e.amount, e.currency, e.category_id, c.name AS category_name, e.vendor_id, v.name AS vendor_name,
    e.entry_date, e.note, e.created_at
FROM entries e
JOIN categories c ON c.user_id = e.user_id AND c.id = e.category_id
LEFT JOIN vendors v ON v.user_id = e.user_id AND v.id = e.vendor_id
LEFT JOIN currencies cur ON cur.code = e.currency
WHERE e.user_id = @user_id AND e.deleted_at IS NULL
    AND (sqlc.narg(after_date)::date IS NULL
        OR (e.entry_date, e.created_at, e.id) < (sqlc.narg(after_date)::date, sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
    AND (sqlc.narg(kind)::text IS NULL OR e.kind = sqlc.narg(kind)::text)
    AND (coalesce(cardinality(@category_ids::uuid[]), 0) = 0 OR e.category_id = ANY(@category_ids::uuid[]))
    AND (sqlc.narg(vendor_id)::uuid IS NULL OR e.vendor_id = sqlc.narg(vendor_id)::uuid)
    AND (sqlc.narg(from_date)::date IS NULL OR e.entry_date >= sqlc.narg(from_date)::date)
    AND (sqlc.narg(to_date)::date IS NULL OR e.entry_date <= sqlc.narg(to_date)::date)
    AND (NOT @refunds_only::boolean OR e.amount < 0)
    -- A builtin collation folds every script's case; the database's C ctype would fold ASCII only.
    AND (sqlc.narg(pattern)::text IS NULL
        OR casefold(unaccent(c.name) COLLATE pg_unicode_fast) LIKE casefold(unaccent(sqlc.narg(pattern)::text) COLLATE pg_unicode_fast)
        OR casefold(unaccent(v.name) COLLATE pg_unicode_fast) LIKE casefold(unaccent(sqlc.narg(pattern)::text) COLLATE pg_unicode_fast)
        OR casefold(unaccent(e.note) COLLATE pg_unicode_fast) LIKE casefold(unaccent(sqlc.narg(pattern)::text) COLLATE pg_unicode_fast)
        -- The number 1780.8 matches 1,780.80 to 1,780.89 in the entry's own currency; a currency not synced yet has 2 minor units.
        OR (abs(e.amount) / power(10::numeric, coalesce(cur.minor_units, 2)) >= sqlc.narg(number)::text::numeric
            AND abs(e.amount) / power(10::numeric, coalesce(cur.minor_units, 2))
                < sqlc.narg(number)::text::numeric + power(10::numeric, -scale(sqlc.narg(number)::text::numeric))))
ORDER BY e.entry_date DESC, e.created_at DESC, e.id DESC
LIMIT @max_rows;

-- name: EntryDayTotals :many
SELECT e.kind, e.currency, e.entry_date, e.category_id, count(*) AS entry_count, sum(e.amount)::bigint AS total
FROM entries e
JOIN categories c ON c.user_id = e.user_id AND c.id = e.category_id
LEFT JOIN vendors v ON v.user_id = e.user_id AND v.id = e.vendor_id
LEFT JOIN currencies cur ON cur.code = e.currency
WHERE e.user_id = @user_id AND e.deleted_at IS NULL
    AND (sqlc.narg(kind)::text IS NULL OR e.kind = sqlc.narg(kind)::text)
    AND (coalesce(cardinality(@category_ids::uuid[]), 0) = 0 OR e.category_id = ANY(@category_ids::uuid[]))
    AND (sqlc.narg(vendor_id)::uuid IS NULL OR e.vendor_id = sqlc.narg(vendor_id)::uuid)
    AND (sqlc.narg(from_date)::date IS NULL OR e.entry_date >= sqlc.narg(from_date)::date)
    AND (sqlc.narg(to_date)::date IS NULL OR e.entry_date <= sqlc.narg(to_date)::date)
    AND (NOT @refunds_only::boolean OR e.amount < 0)
    AND (sqlc.narg(pattern)::text IS NULL
        OR casefold(unaccent(c.name) COLLATE pg_unicode_fast) LIKE casefold(unaccent(sqlc.narg(pattern)::text) COLLATE pg_unicode_fast)
        OR casefold(unaccent(v.name) COLLATE pg_unicode_fast) LIKE casefold(unaccent(sqlc.narg(pattern)::text) COLLATE pg_unicode_fast)
        OR casefold(unaccent(e.note) COLLATE pg_unicode_fast) LIKE casefold(unaccent(sqlc.narg(pattern)::text) COLLATE pg_unicode_fast)
        OR (abs(e.amount) / power(10::numeric, coalesce(cur.minor_units, 2)) >= sqlc.narg(number)::text::numeric
            AND abs(e.amount) / power(10::numeric, coalesce(cur.minor_units, 2))
                < sqlc.narg(number)::text::numeric + power(10::numeric, -scale(sqlc.narg(number)::text::numeric))))
GROUP BY e.kind, e.currency, e.entry_date, e.category_id
ORDER BY e.kind, e.currency, e.entry_date, e.category_id;

-- name: FirstEntryDate :one
SELECT entry_date FROM entries WHERE user_id = $1 AND deleted_at IS NULL ORDER BY entry_date LIMIT 1;

-- name: RecentEntryCurrencies :many
SELECT currency FROM entries
WHERE user_id = @user_id AND deleted_at IS NULL
GROUP BY currency
ORDER BY max(created_at) DESC, currency
LIMIT @max_rows;

-- name: UpdateEntry :execrows
UPDATE entries
SET amount = @amount, currency = @currency, category_id = @category_id, vendor_id = @vendor_id, entry_date = @entry_date, note = @note
WHERE user_id = @user_id AND id = @id AND deleted_at IS NULL;

-- name: ReplaceEntriesVendor :exec
UPDATE entries SET vendor_id = @to_id::uuid WHERE user_id = @user_id AND vendor_id = @from_id::uuid;

-- name: DeleteEntry :execrows
UPDATE entries SET deleted_at = coalesce(deleted_at, @deleted_at::timestamptz) WHERE user_id = @user_id AND id = @id;

-- name: RestoreEntry :execrows
UPDATE entries SET deleted_at = NULL WHERE user_id = @user_id AND id = @id;

-- name: DeleteExpiredIdempotencyKeys :exec
DELETE FROM idempotency_keys WHERE user_id = $1 AND created_at <= $2;

-- name: CreateIdempotencyKey :execrows
INSERT INTO idempotency_keys (user_id, key, request_hash, entry_id, created_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, key) DO NOTHING;

-- name: IdempotencyKey :one
SELECT request_hash, entry_id FROM idempotency_keys WHERE user_id = $1 AND key = $2;

-- unscoped: the startup exchange-rate backfill covers the entry dates of every user (#35).
-- name: EarliestEntryDate :one
SELECT entry_date FROM entries ORDER BY entry_date LIMIT 1;
