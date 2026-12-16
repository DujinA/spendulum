-- name: BudgetTargetVersions :many
SELECT v.start_month, v.amount, v.currency
FROM categories c
LEFT JOIN budget_target_versions v ON v.user_id = c.user_id AND v.category_id = c.id
WHERE c.user_id = @user_id AND c.id = @category_id
ORDER BY v.start_month DESC;

-- name: BudgetTargetsInMonth :many
SELECT v.category_id, v.amount::bigint AS amount, v.currency::text AS currency
FROM (
    SELECT DISTINCT ON (category_id) category_id, amount, currency
    FROM budget_target_versions
    WHERE user_id = @user_id AND start_month <= @month
    ORDER BY category_id, start_month DESC
) v
WHERE v.amount IS NOT NULL;

-- name: SaveBudgetTargetVersion :exec
INSERT INTO budget_target_versions (user_id, category_id, start_month, amount, currency)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, category_id, start_month) DO UPDATE SET amount = excluded.amount, currency = excluded.currency;

-- name: DeleteBudgetTargetVersionsFrom :exec
DELETE FROM budget_target_versions WHERE user_id = @user_id AND category_id = @category_id AND start_month >= @start_month;
