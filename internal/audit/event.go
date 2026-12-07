package audit

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	sqlc "github.com/ratifydata/ratify/internal/db/generated"
)

var db *sqlc.Queries

func Init(queries *sqlc.Queries) {
	db = queries
}

type ActorType string

const (
	USER   ActorType = "user"
	SYSTEM ActorType = "system"
)

type Event struct {
	OrgID      pgtype.UUID     `json:"org_id"`
	UserID     pgtype.UUID     `json:"user_id"`
	ActorType  ActorType       `json:"actor_type"`
	EventType  string          `json:"event_type"`
	EntityType string          `json:"entity_type"`
	EntityID   pgtype.UUID     `json:"entity_id"`
	EventData  json.RawMessage `json:"event_data"`
}

func AddEvent(ctx context.Context, event Event) error {
	return AddEventWithQueries(ctx, db, event)
}

// AddEventWithQueries writes an event using the caller's database transaction.
func AddEventWithQueries(ctx context.Context, queries *sqlc.Queries, event Event) error {
	slog.Info("Adding new event", "event", event.EventType)
	audit, err := queries.CreateAuditEvent(ctx, sqlc.CreateAuditEventParams{
		OrgID:       event.OrgID,
		ActorType:   string(event.ActorType),
		ActorUserID: event.UserID,
		EventType:   event.EventType,
		EntityID:    event.EntityID,
		EntityType:  event.EntityType,
		EventData:   event.EventData,
	})
	if err != nil {
		slog.Error("Error creating audit event", "error", err)
		return err
	}
	slog.Info("Event created", "eventID", audit.ID)
	return nil
}
