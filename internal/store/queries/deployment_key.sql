-- name: GetDeploymentKeyCheck :one
SELECT check_sealed
FROM deployment_key_check
WHERE id = 1;

-- name: SaveDeploymentKeyCheck :exec
INSERT INTO deployment_key_check (id, check_sealed, created_at)
VALUES (1, @check_sealed, @now)
ON CONFLICT (id) DO UPDATE SET
    check_sealed = excluded.check_sealed,
    created_at = excluded.created_at;
