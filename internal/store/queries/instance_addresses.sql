-- name: ListInstanceAddresses :many
SELECT origin
FROM instance_addresses
ORDER BY created_at, origin;

-- name: AddInstanceAddress :exec
INSERT INTO instance_addresses (origin, created_at)
VALUES (@origin, @now)
ON CONFLICT (origin) DO NOTHING;
