-- name: GetDirectory :one
SELECT singleton, id, revision, enabled, config, secret FROM ldap_connections WHERE singleton;

-- name: ShareDirectory :one
SELECT singleton, id, revision, enabled, config, secret FROM ldap_connections WHERE singleton FOR SHARE;

-- name: LockDirectory :one
SELECT singleton, id, revision, enabled, config, secret FROM ldap_connections WHERE singleton FOR UPDATE;

-- name: DirectoryEnabled :one
SELECT enabled FROM ldap_connections;

-- name: DirectoryManaged :one
SELECT ldap_managed(sqlc.arg(user_id)::uuid)::boolean;

-- name: DirectoryManagedEmail :one
SELECT EXISTS (SELECT FROM users WHERE lower(email) = sqlc.arg(email)::text AND deleted_at IS NULL AND ldap_managed(id));

-- name: LockDirectoryMembers :exec
SELECT pg_advisory_xact_lock(741211);

-- name: GetDirectoryMember :one
SELECT user_id FROM user_identities
WHERE provider = 'ldap' AND issuer = $1 AND provider_subject = $2 AND deleted_at IS NULL;

-- name: BindDirectoryIdentity :exec
INSERT INTO user_identities (user_id, provider, issuer, provider_subject, email)
VALUES (sqlc.arg(user_id), 'ldap', sqlc.arg(issuer), sqlc.arg(subject), sqlc.arg(email)::text);

-- name: LockDirectoryUser :exec
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: RefreshDirectoryMember :exec
UPDATE user_identities SET directory_valid_until = now() + interval '15 minutes'
WHERE provider = 'ldap' AND user_id = $1 AND deleted_at IS NULL;

-- name: GetDirectoryAccess :one
SELECT i.issuer, i.provider_subject,
       coalesce(i.directory_valid_until > now(), false)::boolean AS fresh,
       (c.enabled AND c.id::text = i.issuer)::boolean AS enabled, c.revision
FROM user_identities i CROSS JOIN ldap_connections c
WHERE i.provider = 'ldap' AND i.user_id = $1 AND i.deleted_at IS NULL;

-- name: GetDirectoryUserEmail :one
SELECT email FROM users WHERE id = $1;

-- name: SetDirectoryAccess :execrows
UPDATE user_identities
SET directory_valid_until = CASE WHEN sqlc.arg(allowed)::boolean THEN now() + interval '15 minutes' END
WHERE provider = 'ldap' AND issuer = sqlc.arg(issuer) AND provider_subject = sqlc.arg(subject)
    AND user_id = sqlc.arg(user_id) AND deleted_at IS NULL;

-- name: InvalidateDirectoryMember :execrows
UPDATE user_identities SET directory_valid_until = NULL
WHERE user_id = $1 AND provider = 'ldap' AND deleted_at IS NULL;

-- name: PasswordLoginDisabled :one
SELECT EXISTS (SELECT FROM settings WHERE key = 'authentication' AND value->>'password_enabled' = 'false');

-- name: SaveDirectory :exec
UPDATE ldap_connections SET enabled = true, config = sqlc.arg(config), secret = sqlc.arg(secret),
    revision = revision + 1, id = CASE WHEN sqlc.arg(replace_id)::boolean THEN gen_random_uuid() ELSE id END;

-- name: DisableDirectory :exec
UPDATE ldap_connections SET enabled = false, revision = revision + 1;

-- name: InvalidateDirectoryAccess :exec
UPDATE user_identities SET directory_valid_until = NULL WHERE provider = 'ldap' AND deleted_at IS NULL;

-- name: ListDirectoryMembers :many
SELECT id, email FROM users WHERE ldap_managed(id) ORDER BY id;

-- name: HasLocalAdmin :one
SELECT EXISTS (SELECT FROM users WHERE role = 'admin' AND status = 'active' AND deleted_at IS NULL
    AND password_hash IS NOT NULL AND NOT ldap_managed(id) AND id::text <> sqlc.arg(exclude_id)::text);

-- name: LockDirectoryMemberByEmail :one
SELECT id FROM users WHERE lower(email) = sqlc.arg(email)::text AND deleted_at IS NULL FOR UPDATE;

-- name: ClearDirectoryPassword :exec
UPDATE users SET password_hash = NULL WHERE id = $1;
