package contract

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/ratifydata/ratify/internal/apperrors"
	"github.com/ratifydata/ratify/internal/audit"
	sqlc "github.com/ratifydata/ratify/internal/db/generated"
	"github.com/ratifydata/ratify/internal/util"
)

type ConsumerApi struct {
	db           *sqlc.Queries
	transactions contractDB
}

type Create struct {
	ContractId       pgtype.UUID `json:"contract_id"`
	TeamId           pgtype.UUID `json:"team_id"`
	UsageDescription string      `json:"usage_description"`
}

type ApproveConsumer struct {
	ContractID pgtype.UUID `json:"contract_id"`
	ConsumerId pgtype.UUID `json:"consumer_id"`
	Approved   bool        `json:"approved"`
	Reason     string      `json:"reason"`
}

type ConsumerRegistrationModel struct {
	ID               pgtype.UUID        `json:"id"`
	ContractID       pgtype.UUID        `json:"contract_id"`
	ConsumerTeamID   pgtype.UUID        `json:"consumer_team_id"`
	TeamDisplayName  string             `json:"team_display_name"`
	Status           string             `json:"status"`
	UsageDescription pgtype.Text        `json:"usage_description"`
	RegisteredAt     pgtype.Timestamptz `json:"registered_at"`
}

type GetConsumer struct {
	ConsumerRegistrationModel
	ApprovedAt     pgtype.Timestamptz `json:"approved_at"`
	ApprovedBy     pgtype.UUID        `json:"approved_by"`
	ApprovedByName pgtype.Text        `json:"approved_by_name"`
}

func NewConsumer(db contractDB) *ConsumerApi {
	return &ConsumerApi{
		db: sqlc.New(db), transactions: db,
	}
}

func (c *ConsumerApi) Register(ctx context.Context, request *Create) error {
	orgID, err := util.ValidateOrgId(ctx)
	if err != nil {
		return err
	}

	userID, err := util.ValidateUserId(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.transactions, func(tx pgx.Tx) error {
		q := c.db.WithTx(tx)
		_, err := q.GetContract(ctx, sqlc.GetContractParams{ID: request.ContractId, OrgID: orgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return &apperrors.BadRequestError{Err: errors.New("contract not found")}
		}
		if err != nil {
			return err
		}
		_, err = q.GetTeam(ctx, sqlc.GetTeamParams{ID: request.TeamId, OrgID: orgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return &apperrors.BadRequestError{Err: errors.New("team not found")}
		}
		if err != nil {
			return err
		}
		producer, err := q.IsContractProducerMember(ctx, sqlc.IsContractProducerMemberParams{
			ContractID: request.ContractId, OrgID: orgID, UserID: userID,
		})
		if err != nil {
			return err
		}
		params := sqlc.CreateConsumerRegistrationParams{
			ContractID: request.ContractId, ConsumerTeamID: request.TeamId,
			Status:           "pending",
			UsageDescription: pgtype.Text{String: request.UsageDescription, Valid: request.UsageDescription != ""},
		}
		if producer {
			params.Status = "approved"
			params.ApprovedBy = userID
			params.ApprovedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
		} else {
			member, err := q.IsActiveConsumerMember(ctx, sqlc.IsActiveConsumerMemberParams{
				TeamID: request.TeamId, OrgID: orgID, UserID: userID,
			})
			if err != nil {
				return err
			}
			if !member {
				return &apperrors.ForbiddenError{Err: errors.New("producer or consumer team membership is required")}
			}
		}
		registration, err := q.CreateConsumerRegistration(ctx, params)
		if errors.Is(err, pgx.ErrNoRows) {
			return &apperrors.ConflictError{Err: errors.New("consumer registration already exists")}
		}
		if err != nil {
			return err
		}
		data, err := json.Marshal(map[string]any{
			"contract_id": registration.ContractID, "consumer_team_id": registration.ConsumerTeamID,
			"status": registration.Status,
		})
		if err != nil {
			return err
		}
		return audit.AddEventWithQueries(ctx, q, audit.Event{
			OrgID: orgID, UserID: userID, ActorType: audit.USER,
			EventType: "consumer.registered", EntityType: "consumer_registration",
			EntityID: registration.ID, EventData: data,
		})
	})
}

// ApproveConsumer records the producer team's decision on a pending registration.
func (c *ConsumerApi) ApproveConsumer(ctx context.Context, request *ApproveConsumer) error {
	orgID, err := util.ValidateOrgId(ctx)
	if err != nil {
		return err
	}
	userID, err := util.ValidateUserId(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.transactions, func(tx pgx.Tx) error {
		q := c.db.WithTx(tx)
		registration, err := q.GetConsumerForDecision(ctx, sqlc.GetConsumerForDecisionParams{
			ID: request.ConsumerId, ContractID: request.ContractID, OrgID: orgID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return &apperrors.NotFoundError{Err: errors.New("consumer registration not found")}
		}
		if err != nil {
			return err
		}
		if registration.Status != "pending" {
			return &apperrors.ConflictError{Err: errors.New("consumer registration is no longer pending")}
		}

		member, err := q.IsContractProducerMember(ctx, sqlc.IsContractProducerMemberParams{
			ContractID: registration.ContractID, OrgID: orgID, UserID: userID,
		})
		if err != nil {
			return err
		}
		if !member {
			return &apperrors.ForbiddenError{Err: errors.New("producer team membership is required")}
		}

		update := sqlc.UpdateConsumerRegistrationParams{
			ID: registration.ID, UsageDescription: registration.UsageDescription, Status: "denied",
		}
		if request.Approved {
			update.Status = "approved"
			update.ApprovedBy = userID
			update.ApprovedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
		}
		if _, err := q.UpdateConsumerRegistration(ctx, update); err != nil {
			return err
		}
		data, err := json.Marshal(map[string]string{"reason": request.Reason})
		if err != nil {
			return err
		}

		return audit.AddEventWithQueries(ctx, q, audit.Event{
			OrgID:      orgID,
			UserID:     userID,
			ActorType:  audit.USER,
			EventType:  "consumer." + update.Status,
			EntityType: "consumer_registration",
			EntityID:   registration.ID,
			EventData:  data,
		})
	})
}

func (c *ConsumerApi) ListConsumer(ctx context.Context, contractID pgtype.UUID) ([]ConsumerRegistrationModel, error) {
	orgID, err := util.ValidateOrgId(ctx)
	if err != nil {
		return nil, err
	}
	list, err := c.db.ListContractConsumersInOrg(ctx, sqlc.ListContractConsumersInOrgParams{ContractID: contractID, OrgID: orgID})

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &apperrors.NotFoundError{Err: errors.New("consumer not found")}
	}
	if err != nil {
		return nil, err
	}
	consumers := make([]ConsumerRegistrationModel, 0, len(list))
	for _, row := range list {
		consumers = append(consumers, ConsumerRegistrationModel(row))
	}
	return consumers, nil
}

func (c *ConsumerApi) GetConsumer(ctx context.Context, consumerID pgtype.UUID) (*GetConsumer, error) {
	orgID, err := util.ValidateOrgId(ctx)
	if err != nil {
		return nil, err
	}
	registration, err := c.db.GetConsumerInOrg(ctx, sqlc.GetConsumerInOrgParams{ID: consumerID, OrgID: orgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &apperrors.NotFoundError{Err: errors.New("consumer registration not found")}
	}
	if err != nil {
		return nil, err
	}
	return &GetConsumer{
		ConsumerRegistrationModel: ConsumerRegistrationModel{
			ID: registration.ID, ContractID: registration.ContractID,
			ConsumerTeamID: registration.ConsumerTeamID, TeamDisplayName: registration.TeamDisplayName,
			Status: registration.Status, UsageDescription: registration.UsageDescription,
			RegisteredAt: registration.RegisteredAt,
		},
		ApprovedAt: registration.ApprovedAt, ApprovedBy: registration.ApprovedBy,
		ApprovedByName: registration.ApprovedByName,
	}, nil
}

func (c *ConsumerApi) DeregisterTeam(ctx context.Context, contractID, teamID pgtype.UUID) error {
	orgID, err := util.ValidateOrgId(ctx)
	if err != nil {
		return err
	}
	userID, err := util.ValidateUserId(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.transactions, func(tx pgx.Tx) error {
		q := c.db.WithTx(tx)
		registration, err := q.GetConsumerForDeregistration(ctx, sqlc.GetConsumerForDeregistrationParams{
			OrgID: orgID, ContractID: contractID, TeamID: teamID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return &apperrors.NotFoundError{Err: errors.New("consumer registration not found")}
		}
		if err != nil {
			return err
		}
		producer, err := q.IsContractProducerMember(ctx, sqlc.IsContractProducerMemberParams{
			ContractID: contractID, OrgID: orgID, UserID: userID,
		})
		if err != nil {
			return err
		}
		if !producer {
			return &apperrors.ForbiddenError{Err: errors.New("producer team membership is required")}
		}
		if registration.Status == "deregistered" {
			return &apperrors.ConflictError{Err: errors.New("consumer team already deregistered")}
		}
		rows, err := q.DeregisterContractConsumerTeam(ctx, sqlc.DeregisterContractConsumerTeamParams{
			OrgID: orgID, ContractID: contractID, TeamID: teamID,
		})
		if err != nil {
			return err
		}
		if rows == 0 {
			return &apperrors.NotFoundError{Err: errors.New("consumer registration not found")}
		}

		data, err := json.Marshal(map[string]pgtype.UUID{
			"contract_id": contractID, "consumer_team_id": teamID, "registration_id": registration.ID,
		})
		if err != nil {
			return err
		}
		return audit.AddEventWithQueries(ctx, q, audit.Event{
			OrgID:      orgID,
			UserID:     userID,
			ActorType:  audit.USER,
			EventType:  "consumer.deregistered",
			EntityType: "consumer_deregistration",
			EntityID:   teamID,
			EventData:  data,
		})
	})
}
