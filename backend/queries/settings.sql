-- name: CreateSettings :exec
INSERT INTO settings (user_id, primary_currency, time_zone) VALUES ($1, $2, $3);

-- name: Settings :one
SELECT primary_currency, time_zone FROM settings WHERE user_id = $1;

-- name: UpdateSettings :one
UPDATE settings SET
    primary_currency = coalesce(sqlc.narg(primary_currency), primary_currency),
    time_zone = coalesce(sqlc.narg(time_zone), time_zone)
WHERE user_id = @user_id
RETURNING primary_currency, time_zone;
