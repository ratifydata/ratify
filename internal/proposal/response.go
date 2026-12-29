package proposal

import (
	"context"
	"errors"

	"github.com/ratifydata/ratify/internal/apperrors"
	"github.com/ratifydata/ratify/internal/util"

	"github.com/jackc/pgx/v5/pgtype"
	sqlc "github.com/ratifydata/ratify/internal/db/generated"
)

type ConsumerResponse struct {
	ID                     pgtype.UUID        `json:"id"`
	ConsumerTeamID         pgtype.UUID        `json:"consumer_team_id"`
	TeamDisplayName        string             `json:"team_display_name"`
	ResponseType           pgtype.Text        `json:"response_type"`
	RejectionReason        pgtype.Text        `json:"rejection_reason"`
	MigrationDaysRequested pgtype.Int4        `json:"migration_days_requested"`
	MigrationNotes         pgtype.Text        `json:"migration_notes"`
	SubmittedViaLink       bool               `json:"submitted_via_link"`
	RespondedAt            pgtype.Timestamptz `json:"responded_at"`
	CreatedAt              pgtype.Timestamptz `json:"created_at"`
}

type ResponseType string

const (
	ResponseAccepted           ResponseType = "accepted"
	ResponseRejected           ResponseType = "rejected"
	ResponseMigrationRequested ResponseType = "migration_requested"
)

type ApprovalRequest struct {
	ProposalID             pgtype.UUID  `json:"proposal_id"`
	TeamID                 pgtype.UUID  `json:"team_id"`
	ResponseType           ResponseType `json:"response_type"`
	Reason                 pgtype.Text  `json:"reason"`
	MigrationDaysRequested pgtype.Int4  `json:"migration_days_requested"`
	MigrationNotes         pgtype.Text  `json:"migration_notes"`
}

type Response struct {
	transaction contractDB
	db          *sqlc.Queries
}

func NewResponse(t contractDB, db *sqlc.Queries) Response {
	return Response{
		transaction: t,
		db:          db,
	}
}

func (r *Response) Approval(ctx context.Context, data *ApprovalRequest) error {
	orgID, err := util.ValidateOrgId(ctx)
	if err != nil {
		return err
	}
	userID, err := util.ValidateUserId(ctx)
	if err != nil {
		return err
	}

	params := sqlc.SubmitConsumerResponseParams{
		OrgID: orgID, UserID: userID, ProposalID: data.ProposalID,
		TeamID: data.TeamID, ResponseType: string(data.ResponseType),
	}
	switch data.ResponseType {
	case ResponseAccepted:
	case ResponseRejected:
		params.RejectionReason = data.Reason
	case ResponseMigrationRequested:
		params.MigrationDaysRequested = data.MigrationDaysRequested
		params.MigrationNotes = data.MigrationNotes
	default:
		return &apperrors.BadRequestError{Err: errors.New("invalid response_type")}
	}
	count, err := r.db.SubmitConsumerResponse(ctx, params)
	if err != nil {
		return err
	}
	if count == 0 {
		return &apperrors.ForbiddenError{Err: errors.New("cannot respond to this proposal on behalf of this team")}
	}
	return nil
}
