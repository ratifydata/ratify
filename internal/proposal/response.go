package proposal

import "github.com/jackc/pgx/v5/pgtype"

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
