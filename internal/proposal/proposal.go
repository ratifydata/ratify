package proposal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/ratifydata/ratify/internal/apperrors"
	sqlc "github.com/ratifydata/ratify/internal/db/generated"
	"github.com/ratifydata/ratify/internal/util"
)

type contractDB interface {
	sqlc.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

// Proposal manages contract change proposals.
type Proposal struct {
	transaction contractDB
	db          *sqlc.Queries
}

// DraftProposal contains the changes and voting deadline supplied by the raiser.
type DraftProposal struct {
	ContractID  pgtype.UUID `json:"contract_id"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Deadline    time.Time   `json:"deadline"`
	Changes     []Change    `json:"changes"`
}

// Change describes an individual change to a contract element.
type Change struct {
	ChangeType      string          `json:"change_type"`
	AffectedElement string          `json:"affected_element"`
	BeforeValue     json.RawMessage `json:"before_value"`
	AfterValue      json.RawMessage `json:"after_value"`
}

// ClassifiedChange is a stored proposal change with its server-assigned classification.
type ClassifiedChange struct {
	Change
	ID             pgtype.UUID `json:"id"`
	Classification string      `json:"classification"`
}

// CreatedProposal is the committed proposal and its changes in submission order.
type CreatedProposal struct {
	ID                        pgtype.UUID        `json:"id"`
	ContractID                pgtype.UUID        `json:"contract_id"`
	RaisedBy                  pgtype.UUID        `json:"raised_by"`
	Title                     string             `json:"title"`
	Description               string             `json:"description"`
	Status                    string             `json:"status"`
	Deadline                  pgtype.Timestamptz `json:"deadline"`
	CreatedAt                 pgtype.Timestamptz `json:"created_at"`
	ResolvedAt                pgtype.Timestamptz `json:"resolved_at"`
	RequiresUnanimousApproval bool               `json:"requires_unanimous_approval"`
	Changes                   []ClassifiedChange `json:"changes"`
}

// New creates a proposal service backed by the Ratify database.
func New(transaction contractDB) *Proposal {
	db := sqlc.New(transaction)
	return &Proposal{db: db, transaction: transaction}
}

func classify(change Change) (string, error) {
	switch change.ChangeType {
	case "add_column":
		return "additive", nil
	case "remove_column", "modify_column", "rename_column", "add_constraint", "remove_constraint", "modify_sla":
		return "breaking", nil
	default:
		return "", &apperrors.BadRequestError{Err: fmt.Errorf("unknown change type %q", change.ChangeType)}
	}
}

func validateDeadline(deadline, now time.Time) error {
	remaining := deadline.Sub(now)
	if remaining < 24*time.Hour || remaining > 30*24*time.Hour {
		return &apperrors.ValidationError{Err: errors.New("proposal deadline must be between 24 hours and 30 days from now")}
	}
	return nil
}

// DraftProposal classifies and records the proposal, its changes, and its audit event atomically.
func (p *Proposal) DraftProposal(ctx context.Context, draft *DraftProposal) (*CreatedProposal, error) {
	orgID, err := util.ValidateOrgId(ctx)
	if err != nil {
		return nil, err
	}
	userID, err := util.ValidateUserId(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := p.transaction.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin contract initialization: %w", err)
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()

	// Use a separate instance so concurrent calls never share transaction state.
	transactional := &Proposal{db: p.db.WithTx(tx)}

	//Validate Contract is active .
	contract, err := transactional.db.GetContract(ctx, sqlc.GetContractParams{
		OrgID: orgID,
		ID:    draft.ContractID,
	})

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &apperrors.NotFoundError{Err: errors.New("contract not found")}
	}
	if err != nil {
		return nil, err
	}
	if contract.Status != "active" {
		return nil, &apperrors.ConflictError{Err: errors.New("contract status must be 'active'")}
	}

	//Proposal contract validation
	count, err := transactional.db.CheckProposalExistByContract(ctx, contract.ID)
	if err != nil {
		return nil, err
	}
	if count == 1 {
		return nil, &apperrors.ConflictError{Err: errors.New("open proposal exists with the specified contract")}
	}

	if err := validateDeadline(draft.Deadline, time.Now()); err != nil {
		return nil, err
	}

	consumerCount, err := transactional.db.GetConsumerCountByContractID(ctx, contract.ID)
	if err != nil {
		return nil, err
	}
	status := "open"
	if consumerCount == 0 {
		status = "approved"

	}

	changes := make([]sqlc.CreateProposalChangeParams, 0, len(draft.Changes))
	unanimous := false
	for _, change := range draft.Changes {
		classification, err := classify(change)
		if err != nil {
			return nil, err
		}
		unanimous = unanimous || classification == "breaking"
		changes = append(changes, sqlc.CreateProposalChangeParams{
			ChangeType:      change.ChangeType,
			AffectedElement: change.AffectedElement,
			Classification:  classification,
			BeforeValue:     change.BeforeValue,
			AfterValue:      change.AfterValue,
		})
	}
	var result *CreatedProposal
	draftProposal, err := transactional.db.CreateProposal(ctx, sqlc.CreateProposalParams{
		ContractID:                contract.ID,
		RaisedBy:                  userID,
		Title:                     draft.Title,
		Description:               draft.Description,
		Status:                    status,
		Deadline:                  pgtype.Timestamptz{Time: draft.Deadline, Valid: true},
		RequiresUnanimousApproval: unanimous,
	})

	result = &CreatedProposal{
		ID:                        draftProposal.ID,
		ContractID:                draftProposal.ContractID,
		RaisedBy:                  draftProposal.RaisedBy,
		Title:                     draftProposal.Title,
		Description:               draft.Description,
		Status:                    draftProposal.Status,
		Deadline:                  draftProposal.Deadline,
		CreatedAt:                 draftProposal.CreatedAt,
		ResolvedAt:                draftProposal.ResolvedAt,
		RequiresUnanimousApproval: draftProposal.RequiresUnanimousApproval,
	}

	var fieldChanges []ClassifiedChange
	if err != nil {
		return nil, err
	}

	for _, change := range changes {
		change.ProposalID = draftProposal.ID
		saved, err := transactional.db.CreateProposalChange(ctx, change)
		if err != nil {
			return nil, err
		}
		fieldChanges = append(fieldChanges, ClassifiedChange{
			ID:             saved.ID,
			Classification: saved.Classification,
			Change: Change{
				ChangeType:      change.ChangeType,
				AffectedElement: change.AffectedElement,
				BeforeValue:     change.BeforeValue,
				AfterValue:      change.AfterValue,
			},
		})

	}
	result.Changes = fieldChanges

	bytes, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	_, err = transactional.db.CreateAuditEvent(ctx, sqlc.CreateAuditEventParams{
		OrgID:       orgID,
		ActorUserID: userID,
		ActorType:   "user",
		EventType:   "proposal.raised",
		EntityType:  "proposal",
		EntityID:    draftProposal.ID,
		EventData:   bytes,
	})
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit contract initialization: %w", err)
	}
	return result, err

}
