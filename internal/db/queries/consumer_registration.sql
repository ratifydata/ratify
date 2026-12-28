-- name: CreateConsumerRegistration :one
INSERT INTO consumer_registrations (
    contract_id,
    consumer_team_id,
    approved_by,
    status,
    usage_description,
    approved_at
) VALUES (
    $1, $2, $3, $4, $5, $6
)
ON CONFLICT (contract_id, consumer_team_id) DO UPDATE SET
    status = EXCLUDED.status,
    usage_description = EXCLUDED.usage_description,
    registered_at = clock_timestamp(),
    approved_by = EXCLUDED.approved_by,
    approved_at = EXCLUDED.approved_at
WHERE consumer_registrations.status = 'deregistered'
RETURNING *;

-- name: GetConsumerRegistration :one
SELECT * FROM consumer_registrations
WHERE id = $1;

-- name: GetConsumerCountByContractID :one
SELECT COUNT(*) FROM consumer_registrations WHERE contract_id = $1
AND status = 'approved';

-- name: GetConsumerRegistrationByContractAndTeam :one
SELECT * FROM consumer_registrations
WHERE contract_id = $1
  AND consumer_team_id = $2;

-- name: ListConsumerRegistrationsByContract :many
SELECT sqlc.embed(r), t.name FROM consumer_registrations r
JOIN contracts c ON c.id = r.contract_id
JOIN teams t ON t.id = r.consumer_team_id
WHERE contract_id = $1
ORDER BY registered_at DESC;


-- name: UpdateConsumerRegistration :one
UPDATE consumer_registrations
SET
    approved_by = $2,
    status = $3,
    usage_description = $4,
    approved_at = $5
WHERE id = $1
RETURNING *;



-- name: ListContractConsumersInOrg :many
SELECT r.id, r.contract_id, r.consumer_team_id, t.name AS team_display_name,
       r.status, r.usage_description, r.registered_at
FROM consumer_registrations r
JOIN contracts c ON c.id = r.contract_id
JOIN teams t ON t.id = r.consumer_team_id AND t.org_id = c.org_id
WHERE r.contract_id = $1 AND c.org_id = $2
ORDER BY r.registered_at DESC;

-- name: GetConsumerInOrg :one
SELECT r.id, r.contract_id, r.consumer_team_id, t.name AS team_display_name,
       r.status, r.usage_description, r.registered_at, r.approved_at,
       u.id AS approved_by, u.display_name AS approved_by_name
FROM consumer_registrations r
JOIN contracts c ON c.id = r.contract_id
JOIN teams t ON t.id = r.consumer_team_id AND t.org_id = c.org_id
LEFT JOIN users u ON u.id = r.approved_by AND u.org_id = c.org_id
WHERE r.id = $1 AND c.org_id = $2;


-- name: GetConsumerForDecision :one
SELECT r.* FROM consumer_registrations r
JOIN contracts c ON c.id = r.contract_id
WHERE r.id = $1 AND c.org_id = $2 AND r.contract_id = $3
FOR UPDATE OF r;

-- name: IsContractProducerMember :one
SELECT EXISTS (
    SELECT 1 FROM contracts c
    JOIN teams t ON t.id = c.producer_team_id AND t.org_id = c.org_id
    JOIN team_members m ON m.team_id = t.id
    JOIN users u ON u.id = m.user_id AND u.org_id = c.org_id
    WHERE c.id = sqlc.arg(contract_id) AND c.org_id = sqlc.arg(org_id)
    AND m.user_id = sqlc.arg(user_id) AND m.deleted_at IS NULL AND u.is_active
    FOR SHARE OF m, u, c
) AS is_member;

-- name: IsActiveConsumerMember :one
SELECT EXISTS (
    SELECT 1 FROM team_members m
    JOIN users u ON u.id = m.user_id
    WHERE m.team_id = sqlc.arg(team_id) AND m.user_id = sqlc.arg(user_id)
      AND u.org_id = sqlc.arg(org_id) AND u.is_active AND m.deleted_at IS NULL
    FOR SHARE OF m, u
) AS is_member;

-- name: GetConsumerForDeregistration :one
SELECT r.* FROM consumer_registrations r
JOIN contracts c ON c.id = r.contract_id
WHERE c.org_id = sqlc.arg(org_id) AND r.contract_id = sqlc.arg(contract_id)
  AND r.consumer_team_id = sqlc.arg(team_id)
FOR UPDATE OF r;

-- name: DeregisterContractConsumerTeam :execrows
UPDATE consumer_registrations r SET status = 'deregistered'
FROM contracts c
WHERE r.contract_id = c.id AND c.org_id = sqlc.arg(org_id)
  AND r.contract_id = sqlc.arg(contract_id) AND r.consumer_team_id = sqlc.arg(team_id);
