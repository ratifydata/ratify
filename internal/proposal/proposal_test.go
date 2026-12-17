package proposal

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/ratifydata/ratify/internal/apperrors"
	sqlc "github.com/ratifydata/ratify/internal/db/generated"
	"github.com/ratifydata/ratify/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestDeadline(t *testing.T) {
	now := time.Now()
	require.Error(t, validateDeadline(now.Add(24*time.Hour-time.Nanosecond), now))
	require.NoError(t, validateDeadline(now.Add(24*time.Hour), now))
	require.NoError(t, validateDeadline(now.Add(30*24*time.Hour), now))
	require.Error(t, validateDeadline(now.Add(30*24*time.Hour+time.Nanosecond), now))
}

func TestDraftProposal(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL containers")
	}
	db, err := testutil.InitializePostgresContainer()
	require.NoError(t, err)
	t.Cleanup(func() {
		db.Internal.Pool.Close()
		require.NoError(t, db.External.DB.Close())
		testutil.TerminateContainer(db.Internal.Container, db.External.Container)
	})
	pool := db.Internal.Pool
	q := sqlc.New(pool)
	service := New(pool)
	ctx := t.Context()
	org, err := q.CreateOrganization(ctx, sqlc.CreateOrganizationParams{Name: "Drafts", Slug: "drafts"})
	require.NoError(t, err)
	user, err := q.CreateUser(ctx, sqlc.CreateUserParams{OrgID: org.ID, Email: "producer@example.com", IsActive: true})
	require.NoError(t, err)
	producer, err := q.CreateTeam(ctx, sqlc.CreateTeamParams{OrgID: org.ID, Name: "Producers"})
	require.NoError(t, err)
	consumer, err := q.CreateTeam(ctx, sqlc.CreateTeamParams{OrgID: org.ID, Name: "Consumers"})
	require.NoError(t, err)
	connection, err := q.CreateDatabaseConnection(ctx, sqlc.CreateDatabaseConnectionParams{
		OrgID: org.ID, PasswordEncrypted: []byte("encrypted"), Nonce: []byte("nonce"),
	})
	require.NoError(t, err)
	ctx = context.WithValue(context.WithValue(ctx, "OrgID", org.ID), "UserID", user.ID)
	newDraft := func(t *testing.T, status string) DraftProposal {
		t.Helper()
		contract, err := q.CreateContract(ctx, sqlc.CreateContractParams{
			OrgID: org.ID, ProducerTeamID: producer.ID, ConnectionID: connection.ID, TableName: t.Name(), Status: status,
		})
		require.NoError(t, err)
		return DraftProposal{ContractID: contract.ID, Title: "Update orders", Deadline: time.Now().Add(48 * time.Hour),
			Changes: []Change{{ChangeType: "add_column", AffectedElement: "note", AfterValue: json.RawMessage(`{"type":"text"}`)}}}
	}
	register := func(t *testing.T, id pgtype.UUID) {
		t.Helper()
		_, err := q.CreateConsumerRegistration(ctx, sqlc.CreateConsumerRegistrationParams{
			ContractID: id, ConsumerTeamID: consumer.ID, Status: "approved",
		})
		require.NoError(t, err)
	}

	t.Run("list proposals by contract and status", func(t *testing.T) {
		draft := newDraft(t, "active")
		created, err := service.DraftProposal(ctx, &draft)
		require.NoError(t, err)

		matching, err := service.ListProposals(ctx, "approved", draft.ContractID)
		require.NoError(t, err)
		require.Len(t, matching, 1)
		require.Equal(t, created.ID, matching[0].ID)

		byContract, err := service.ListProposals(ctx, "", draft.ContractID)
		require.NoError(t, err)
		require.Equal(t, matching, byContract)

		wrongStatus, err := service.ListProposals(ctx, "open", draft.ContractID)
		require.NoError(t, err)
		require.Empty(t, wrongStatus)

		byStatus, err := service.ListProposals(ctx, "approved", pgtype.UUID{})
		require.NoError(t, err)
		require.Contains(t, byStatus, matching[0])

		unknownContract, err := service.ListProposals(ctx, "", created.ID)
		require.NoError(t, err)
		require.Empty(t, unknownContract)
	})
	t.Run("get proposal includes changes and responding team", func(t *testing.T) {
		draft := newDraft(t, "active")
		register(t, draft.ContractID)
		created, err := service.DraftProposal(ctx, &draft)
		require.NoError(t, err)
		response, err := q.CreateConsumerResponse(ctx, sqlc.CreateConsumerResponseParams{
			ProposalID: created.ID, ConsumerTeamID: consumer.ID,
		})
		require.NoError(t, err)

		addMembership := func(teamID pgtype.UUID) {
			t.Helper()
			_, err := q.CreateTeamMember(ctx, sqlc.CreateTeamMemberParams{
				UserID: user.ID, TeamID: teamID, Role: "member",
			})
			require.NoError(t, err)
		}
		addResponseTeam := func(name string) pgtype.UUID {
			t.Helper()
			team, err := q.CreateTeam(ctx, sqlc.CreateTeamParams{OrgID: org.ID, Name: name})
			require.NoError(t, err)
			_, err = q.CreateConsumerResponse(ctx, sqlc.CreateConsumerResponseParams{
				ProposalID: created.ID, ConsumerTeamID: team.ID,
			})
			require.NoError(t, err)
			return team.ID
		}
		assertVisibleTeams := func(want ...pgtype.UUID) {
			t.Helper()
			got, err := service.GetProposal(ctx, created.ID)
			require.NoError(t, err)
			var teams []pgtype.UUID
			for _, response := range got.Responses {
				teams = append(teams, response.ConsumerTeamID)
			}
			require.ElementsMatch(t, want, teams)
		}
		second := addResponseTeam("Analytics")
		third := addResponseTeam("Reporting")
		assertVisibleTeams()
		addMembership(consumer.ID)
		got, err := service.GetProposal(ctx, created.ID)
		require.NoError(t, err)
		require.Equal(t, created.ID, got.ID)
		require.Equal(t, user.Email, got.RaisedByEmail)
		require.Len(t, got.Changes, 1)
		require.Equal(t, draft.Changes[0].AffectedElement, got.Changes[0].AffectedElement)
		require.JSONEq(t, string(draft.Changes[0].AfterValue), string(got.Changes[0].AfterValue))
		require.Len(t, got.Responses, 1)
		require.Equal(t, response.ID, got.Responses[0].ID)
		require.Equal(t, consumer.ID, got.Responses[0].ConsumerTeamID)
		require.Equal(t, consumer.Name, got.Responses[0].TeamDisplayName)

		addMembership(second)
		assertVisibleTeams(consumer.ID, second)
		addMembership(producer.ID)
		assertVisibleTeams(consumer.ID, second, third)
		_, err = q.RemoveTeamMember(ctx, sqlc.RemoveTeamMemberParams{TeamID: producer.ID, UserID: user.ID})
		require.NoError(t, err)
		assertVisibleTeams(consumer.ID, second)

		viewer, err := q.CreateUser(ctx, sqlc.CreateUserParams{OrgID: org.ID, Email: "viewer@example.com", IsActive: true})
		require.NoError(t, err)
		_, err = q.CreateTeamMember(ctx, sqlc.CreateTeamMemberParams{TeamID: producer.ID, UserID: viewer.ID, Role: "member"})
		require.NoError(t, err)
		producerView, err := service.GetProposal(context.WithValue(ctx, "UserID", viewer.ID), created.ID)
		require.NoError(t, err)
		require.Len(t, producerView.Responses, 3)

		other, err := q.CreateOrganization(ctx, sqlc.CreateOrganizationParams{Name: "Other", Slug: "other"})
		require.NoError(t, err)
		_, err = service.GetProposal(context.WithValue(ctx, "OrgID", other.ID), created.ID)
		require.ErrorAs(t, err, new(*apperrors.NotFoundError))
	})
	t.Run("auto-approval persists classified changes and audit", func(t *testing.T) {
		draft := newDraft(t, "active")
		draft.Changes = append(draft.Changes, Change{ChangeType: "remove_column", AffectedElement: "legacy"})
		got, err := service.DraftProposal(ctx, &draft)
		require.NoError(t, err)
		require.NotNil(t, got)
		require.True(t, got.ID.Valid)
		require.Equal(t, draft.ContractID, got.ContractID)
		require.Equal(t, user.ID, got.RaisedBy)
		require.Equal(t, "approved", got.Status)
		require.True(t, got.ResolvedAt.Valid)
		require.True(t, got.RequiresUnanimousApproval)
		stored, err := q.GetProposal(ctx, got.ID)
		require.NoError(t, err)
		require.Equal(t, got.Status, stored.Status)
		require.Equal(t, got.ResolvedAt, stored.ResolvedAt)
		require.True(t, stored.RequiresUnanimousApproval)
		require.Len(t, got.Changes, len(draft.Changes))
		for i, class := range []string{"additive", "breaking"} {
			change := got.Changes[i]
			require.Equal(t, draft.Changes[i], change.Change)
			require.Equal(t, class, change.Classification)
			row, err := q.GetProposalChange(ctx, change.ID)
			require.NoError(t, err)
			require.Equal(t, got.ID, row.ProposalID)
			require.Equal(t, class, row.Classification)
		}
		events, err := q.ListAuditEventsByEntity(ctx, sqlc.ListAuditEventsByEntityParams{EntityType: "proposal", EntityID: got.ID})
		require.NoError(t, err)
		require.Len(t, events, 1)
		require.Equal(t, "proposal.raised", events[0].EventType)
		require.Equal(t, user.ID, events[0].ActorUserID)
		payload, err := json.Marshal(got)
		require.NoError(t, err)
		require.JSONEq(t, string(payload), string(events[0].EventData))
	})
	t.Run("approved consumer keeps proposal open and blocks another draft", func(t *testing.T) {
		draft := newDraft(t, "active")
		register(t, draft.ContractID)
		got, err := service.DraftProposal(ctx, &draft)
		require.NoError(t, err)
		require.Equal(t, "open", got.Status)
		require.False(t, got.ResolvedAt.Valid)
		require.False(t, got.RequiresUnanimousApproval)
		second, err := service.DraftProposal(ctx, &draft)
		require.ErrorAs(t, err, new(*apperrors.ConflictError))
		require.Nil(t, second)
		rows, err := q.ListProposalsByContract(ctx, draft.ContractID)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, got.ID, rows[0].ID)
	})
	for _, tc := range []struct {
		name, status, changeType string
		remaining                time.Duration
		wantErr                  any
	}{
		{"inactive contract", "draft", "add_column", 48 * time.Hour, new(*apperrors.ConflictError)},
		{"deadline too soon", "active", "add_column", 23 * time.Hour, new(*apperrors.ValidationError)},
		{"deadline too late", "active", "add_column", 31 * 24 * time.Hour, new(*apperrors.ValidationError)},
		{"unknown change", "active", "unknown", 48 * time.Hour, new(*apperrors.BadRequestError)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := newDraft(t, tc.status)
			draft.Deadline = time.Now().Add(tc.remaining)
			draft.Changes[0].ChangeType = tc.changeType
			got, err := service.DraftProposal(ctx, &draft)
			require.ErrorAs(t, err, tc.wantErr)
			require.Nil(t, got)
			rows, err := q.ListProposalsByContract(ctx, draft.ContractID)
			require.NoError(t, err)
			require.Empty(t, rows)
		})
	}
	t.Run("failed audit rolls back proposal and changes", func(t *testing.T) {
		draft := newDraft(t, "active")
		// Apply the fault only to new events in this disposable database.
		_, err := pool.Exec(ctx, `ALTER TABLE audit_events ADD CONSTRAINT reject_raised_event CHECK (event_type <> 'proposal.raised') NOT VALID`)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := pool.Exec(ctx, `ALTER TABLE audit_events DROP CONSTRAINT reject_raised_event`)
			require.NoError(t, err)
		})
		got, err := service.DraftProposal(ctx, &draft)
		require.ErrorContains(t, err, "reject_raised_event")
		require.Nil(t, got)
		rows, err := q.ListProposalsByContract(ctx, draft.ContractID)
		require.NoError(t, err)
		require.Empty(t, rows)
	})
}
