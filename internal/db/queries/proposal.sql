-- name: CreateProposal :one
INSERT INTO proposals (
    contract_id,
    raised_by,
    title,
    description,
    status,
    deadline,
    requires_unanimous_approval,
    resolved_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, CASE WHEN $5 = 'approved' THEN NOW() END
) RETURNING *;

-- name: GetProposal :one
SELECT * FROM proposals
WHERE id = $1;

-- name: GetProposalByOrg :one
SELECT p.id, p.contract_id,
       c.display_name AS contract_display_name, c.schema_name AS contract_schema_name,
       p.raised_by, u.email AS raised_by_email, u.display_name AS raised_by_display_name,
       p.title, p.description, p.status, p.deadline, p.created_at, p.resolved_at,
       p.requires_unanimous_approval
FROM proposals p
JOIN contracts c ON c.id = p.contract_id
JOIN users u ON u.id = p.raised_by AND u.org_id = c.org_id
WHERE c.org_id = sqlc.arg(org_id) AND p.id = sqlc.arg(id);

-- name: CheckProposalExistByContract :one
SELECT COUNT(*) FROM proposals
WHERE contract_id = $1
AND status = 'open';

-- name: ListProposalsByOrg :many
SELECT p.id, p.contract_id,
       c.display_name AS contract_display_name, c.schema_name AS contract_schema_name,
       p.raised_by, u.email AS raised_by_email, u.display_name AS raised_by_display_name,
       p.title, p.description, p.status, p.deadline, p.created_at, p.resolved_at,
       p.requires_unanimous_approval
FROM proposals p
JOIN contracts c ON c.id = p.contract_id
JOIN users u ON u.id = p.raised_by AND u.org_id = c.org_id
WHERE c.org_id = sqlc.arg(org_id)
AND (COALESCE(sqlc.arg(status)::text, '') = '' OR p.status = sqlc.arg(status))
AND (sqlc.narg(contract_id)::uuid IS NULL OR p.contract_id = sqlc.narg(contract_id))
ORDER BY p.created_at DESC, p.id DESC;

-- name: ListProposalsByContract :many
SELECT * FROM proposals
WHERE contract_id = $1
ORDER BY created_at DESC;

-- name: ListProposalsByRaiser :many
SELECT * FROM proposals
WHERE raised_by = $1
ORDER BY created_at DESC;

-- name: ListProposalsByStatus :many
SELECT * FROM proposals
WHERE status = $1
ORDER BY deadline;

-- name: UpdateProposal :one
UPDATE proposals
SET
    title = $2,
    description = $3,
    status = $4,
    deadline = $5,
    requires_unanimous_approval = $6,
    resolved_at = $7
WHERE id = $1
RETURNING *;

-- name: DeleteProposal :exec
DELETE FROM proposals
WHERE id = $1;

-- name: GetProposalDraftState :one
SELECT EXISTS (
    SELECT 1 FROM proposals
    WHERE proposals.contract_id = sqlc.arg(contract_id) AND status = 'open'
) AS has_open_proposal, EXISTS (
    SELECT 1 FROM consumer_registrations
    WHERE consumer_registrations.contract_id = sqlc.arg(contract_id) AND status = 'approved'
) AS has_consumers;
