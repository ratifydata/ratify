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

-- name: CheckProposalExistByContract :one
SELECT COUNT(*) FROM proposals
WHERE contract_id = $1
AND status = 'open';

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
