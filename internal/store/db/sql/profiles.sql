-- name: InsertProfile :one
INSERT INTO
    profiles (name, kind, credential, org_id, org_name, created_at, updated_at)
VALUES
    (?, ?, ?, ?, ?, ?, ?)
RETURNING
    *;

-- name: GetProfileByName :one
SELECT
    *
FROM
    profiles
WHERE
    name = ?;

-- name: GetProfileByID :one
SELECT
    *
FROM
    profiles
WHERE
    id = ?;

-- name: ListProfiles :many
SELECT
    *
FROM
    profiles
ORDER BY
    name ASC;

-- name: UpdateProfileCredential :execrows
UPDATE
    profiles
SET
    credential = sqlc.arg(credential),
    updated_at = sqlc.arg(updated_at)
WHERE
    id = sqlc.arg(id)
    AND credential = sqlc.arg(previous);

-- name: UpdateProfileOrg :execrows
UPDATE
    profiles
SET
    org_id = ?,
    org_name = ?,
    updated_at = ?
WHERE
    id = ?;

-- name: DeleteProfile :execrows
DELETE FROM
    profiles
WHERE
    id = ?;

-- name: GetActiveProfileID :one
SELECT
    profile_id
FROM
    active_profile
WHERE
    id = 1;

-- name: SetActiveProfileID :execrows
INSERT INTO
    active_profile (id, profile_id)
SELECT
    1,
    profiles.id
FROM
    profiles
WHERE
    profiles.id = sqlc.arg(profile_id)
ON CONFLICT (id) DO UPDATE SET
    profile_id = excluded.profile_id;

-- name: ClearActiveProfileIfID :exec
UPDATE
    active_profile
SET
    profile_id = NULL
WHERE
    id = 1
    AND profile_id = ?;
