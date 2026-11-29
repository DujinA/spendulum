-- name: UseVendor :one
INSERT INTO vendors (id, user_id, name, key)
VALUES (@id, @user_id, @name, @key)
ON CONFLICT (user_id, key) DO UPDATE SET archived = false WHERE vendors.user_id = @user_id
RETURNING id;

-- name: Vendor :one
SELECT v.id, v.name, v.key, v.archived,
    (SELECT count(*) FROM entries e WHERE e.user_id = v.user_id AND e.vendor_id = v.id AND e.deleted_at IS NULL) AS use_count,
    (SELECT count(*) FROM entries e WHERE e.user_id = v.user_id AND e.vendor_id = v.id) AS entry_count
FROM vendors v
WHERE v.user_id = @user_id AND v.id = @id;

-- name: VendorByKey :one
SELECT v.id, v.name, v.key, v.archived,
    (SELECT count(*) FROM entries e WHERE e.user_id = v.user_id AND e.vendor_id = v.id AND e.deleted_at IS NULL) AS use_count,
    (SELECT count(*) FROM entries e WHERE e.user_id = v.user_id AND e.vendor_id = v.id) AS entry_count
FROM vendors v
WHERE v.user_id = @user_id AND v.key = @key;

-- name: UpdateVendor :execrows
UPDATE vendors SET name = @name, key = @key, archived = @archived WHERE user_id = @user_id AND id = @id;

-- name: DeleteVendor :execrows
DELETE FROM vendors WHERE user_id = $1 AND id = $2;

-- name: Vendors :many
SELECT v.id, v.name, v.key, v.archived,
    (SELECT count(*) FROM entries e WHERE e.user_id = v.user_id AND e.vendor_id = v.id) AS entry_count
FROM vendors v
WHERE v.user_id = $1;

-- name: VendorUses :many
SELECT DISTINCT ON (e.vendor_id)
    e.vendor_id::uuid AS vendor_id,
    count(*) OVER (PARTITION BY e.vendor_id) AS use_count,
    e.category_id,
    c.name AS category_name,
    e.currency
FROM entries e
JOIN categories c ON c.user_id = e.user_id AND c.id = e.category_id
WHERE e.user_id = @user_id AND (sqlc.arg(kind)::text = '' OR e.kind = sqlc.arg(kind)::text)
    AND e.vendor_id IS NOT NULL AND e.deleted_at IS NULL
ORDER BY e.vendor_id, e.entry_date DESC, e.created_at DESC, e.id DESC;
