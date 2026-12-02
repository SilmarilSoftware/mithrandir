-- name: ListInstanceAddresses :many
SELECT origin
FROM instance_addresses
ORDER BY created_at, origin;

-- name: AddInstanceAddress :exec
INSERT INTO instance_addresses (origin, created_at)
VALUES (@origin, @now)
ON CONFLICT (origin) DO NOTHING;

-- name: AdminAddInstanceAddress :execrows
-- Adding an address already listed keeps it, and still counts as a row.
INSERT INTO instance_addresses (origin, created_at)
SELECT @origin, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (origin) DO UPDATE SET origin = excluded.origin;

-- name: AdminDeleteInstanceAddress :execrows
-- The last address is kept; the caller tells the cases apart.
DELETE FROM instance_addresses
WHERE instance_addresses.origin = @origin
  AND (SELECT count(*) FROM instance_addresses other) > 1
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminListInstanceAddresses :many
SELECT origin
FROM instance_addresses
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY created_at, origin;
