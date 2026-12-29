-- name: CreateConsumerResponse :one
INSERT INTO consumer_responses (
    proposal_id,
    consumer_team_id,
    response_token_hash,
    response_type,
    rejection_reason,
    migration_days_requested,
    migration_notes,
    submitted_via_link,
    token_expires_at,
    responded_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
) RETURNING *;

-- name: GetConsumerResponse :one
SELECT * FROM consumer_responses
WHERE id = $1;

-- name: GetConsumerResponseByProposalAndTeam :one
SELECT * FROM consumer_responses
WHERE proposal_id = $1
  AND consumer_team_id = $2;

-- name: GetConsumerResponseByTokenHash :one
SELECT * FROM consumer_responses
WHERE response_token_hash = $1;


-- name: ListProposalResponsesWithTeam :many
SELECT r.id, r.consumer_team_id, t.name AS team_display_name,
       r.response_type, r.rejection_reason, r.migration_days_requested,
       r.migration_notes, r.submitted_via_link, r.responded_at, r.created_at
FROM consumer_responses r
JOIN teams t ON t.id = r.consumer_team_id
JOIN proposals p ON p.id = r.proposal_id
JOIN contracts c ON c.id = p.contract_id AND c.org_id = t.org_id
WHERE r.proposal_id = sqlc.arg(proposal_id) AND c.org_id = sqlc.arg(org_id)
  AND EXISTS (
      SELECT 1 FROM team_members m
      WHERE m.user_id = sqlc.arg(user_id) AND m.deleted_at IS NULL
        AND m.team_id IN (c.producer_team_id, r.consumer_team_id)
  )
ORDER BY r.created_at, r.id;

-- name: ListConsumerResponsesByTeam :many
SELECT * FROM consumer_responses
WHERE consumer_team_id = $1
ORDER BY created_at DESC;

-- name: UpdateConsumerResponse :one
UPDATE consumer_responses
SET
    response_token_hash = $2,
    response_type = $3,
    rejection_reason = $4,
    migration_days_requested = $5,
    migration_notes = $6,
    submitted_via_link = $7,
    token_expires_at = $8,
    responded_at = $9
WHERE id = $1
RETURNING *;

-- name: SubmitConsumerResponse :execrows
INSERT INTO consumer_responses (
    proposal_id, consumer_team_id, response_type, rejection_reason,
    migration_days_requested, migration_notes, responded_at
)
SELECT p.id, t.id, sqlc.arg(response_type)::text, sqlc.narg(rejection_reason)::text,
       sqlc.narg(migration_days_requested)::int, sqlc.narg(migration_notes)::text, clock_timestamp()
FROM proposals p
JOIN contracts c ON c.id = p.contract_id
JOIN consumer_registrations cr ON cr.contract_id = c.id AND cr.status = 'approved'
JOIN teams t ON t.id = cr.consumer_team_id AND t.org_id = c.org_id
JOIN team_members m ON m.team_id = t.id AND m.deleted_at IS NULL
JOIN users u ON u.id = m.user_id AND u.org_id = c.org_id AND u.is_active
WHERE p.id = sqlc.arg(proposal_id) AND c.org_id = sqlc.arg(org_id)
  AND t.id = sqlc.arg(team_id) AND u.id = sqlc.arg(user_id)
  AND p.status = 'open' AND p.deadline > NOW()
FOR SHARE OF p, cr, m, u
ON CONFLICT (proposal_id, consumer_team_id) DO UPDATE SET
    response_type = EXCLUDED.response_type,
    rejection_reason = EXCLUDED.rejection_reason,
    migration_days_requested = EXCLUDED.migration_days_requested,
    migration_notes = EXCLUDED.migration_notes,
    submitted_via_link = false,
    response_token_hash = NULL,
    token_expires_at = NULL,
    responded_at = clock_timestamp();
