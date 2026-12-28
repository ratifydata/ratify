package contract

import (
	"encoding/json"
	"testing"

	"github.com/ratifydata/ratify/internal/apperrors"
	"github.com/ratifydata/ratify/internal/audit"
	sqlc "github.com/ratifydata/ratify/internal/db/generated"
	"github.com/stretchr/testify/require"
)

func TestApproveConsumer(t *testing.T) {
	audit.Init(sqlc.New(testDB.Internal.Pool))
	for _, tc := range []struct {
		status   string
		approved bool
		reason   string
	}{
		{"approved", true, ""},
		{"denied", false, "Dataset is restricted"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			f := newContractFixture(t)
			c := NewConsumer(testDB.Internal.Pool)
			contract, err := f.api.CreateContract(f.ctx, f.orgID, f.args)
			require.NoError(t, err)
			consumer, err := f.queries.CreateTeam(f.ctx, sqlc.CreateTeamParams{OrgID: f.orgID, Name: "Analytics"})
			require.NoError(t, err)
			_, err = f.queries.CreateTeamMember(f.ctx, sqlc.CreateTeamMemberParams{TeamID: consumer.ID, UserID: f.userID, Role: "member"})
			require.NoError(t, err)
			require.NoError(t, c.Register(f.ctx, &Create{ContractId: contract.ID, TeamId: consumer.ID, UsageDescription: "Analytics"}))
			pending, err := f.queries.GetConsumerRegistrationByContractAndTeam(f.ctx, sqlc.GetConsumerRegistrationByContractAndTeamParams{
				ContractID: contract.ID, ConsumerTeamID: consumer.ID,
			})
			require.NoError(t, err)
			request := &ApproveConsumer{ContractID: contract.ID, ConsumerId: pending.ID, Approved: tc.approved, Reason: tc.reason}
			require.ErrorAs(t, c.ApproveConsumer(f.ctx, request), new(*apperrors.ForbiddenError))
			_, err = f.queries.CreateTeamMember(f.ctx, sqlc.CreateTeamMemberParams{TeamID: f.args.TeamId, UserID: f.userID, Role: "member"})
			require.NoError(t, err)
			other := newContractFixture(t)
			require.ErrorAs(t, c.ApproveConsumer(other.ctx, request), new(*apperrors.NotFoundError))
			require.NoError(t, c.ApproveConsumer(f.ctx, request))
			require.ErrorAs(t, c.ApproveConsumer(f.ctx, request), new(*apperrors.ConflictError))
			saved, err := c.GetConsumer(f.ctx, pending.ID)
			require.NoError(t, err)
			require.Equal(t, tc.status, saved.Status)
			require.Equal(t, pending.UsageDescription, saved.UsageDescription)
			require.Equal(t, tc.approved, saved.ApprovedAt.Valid)
			require.Equal(t, tc.approved, saved.ApprovedBy.Valid)
			if tc.approved {
				require.Equal(t, f.userID, saved.ApprovedBy)
			}
			events, err := f.queries.ListAuditEventsByEntity(f.ctx, sqlc.ListAuditEventsByEntityParams{
				EntityType: "consumer_registration", EntityID: pending.ID,
			})
			require.NoError(t, err)
			require.Len(t, events, 2)
			require.Equal(t, "consumer.registered", events[1].EventType)
			require.Equal(t, "consumer."+tc.status, events[0].EventType)
			require.Equal(t, f.userID, events[0].ActorUserID)
			require.Equal(t, f.orgID, events[0].OrgID)
			var data map[string]string
			require.NoError(t, json.Unmarshal(events[0].EventData, &data))
			require.Equal(t, map[string]string{"reason": tc.reason}, data)
		})
	}
}

func TestConcurrentConsumerRegistration(t *testing.T) {
	f := newContractFixture(t)
	api := NewConsumer(testDB.Internal.Pool)
	contract, err := f.api.CreateContract(f.ctx, f.orgID, f.args)
	require.NoError(t, err)
	_, err = f.queries.CreateTeamMember(f.ctx, sqlc.CreateTeamMemberParams{TeamID: f.args.TeamId, UserID: f.userID, Role: "member"})
	require.NoError(t, err)
	request := Create{ContractId: contract.ID, TeamId: f.args.TeamId}
	registerTwice := func() {
		t.Helper()
		results := make(chan error, 2)
		for range 2 {
			go func() { results <- api.Register(f.ctx, &request) }()
		}
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		require.NoError(t, first)
		require.ErrorAs(t, second, new(*apperrors.ConflictError))
	}
	registerTwice()
	list, err := api.ListConsumer(f.ctx, contract.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NoError(t, api.DeregisterTeam(f.ctx, contract.ID, request.TeamId))
	request.UsageDescription = "New use"
	registerTwice()
	updated, err := api.GetConsumer(f.ctx, list[0].ID)
	require.NoError(t, err)
	require.Equal(t, request.UsageDescription, updated.UsageDescription.String)
	require.True(t, updated.RegisteredAt.Time.After(list[0].RegisteredAt.Time))
}

func TestListConsumerIncludesTeamName(t *testing.T) {
	f := newContractFixture(t)
	api := NewConsumer(testDB.Internal.Pool)
	contract, err := f.api.CreateContract(f.ctx, f.orgID, f.args)
	require.NoError(t, err)
	team, err := f.queries.CreateTeam(f.ctx, sqlc.CreateTeamParams{OrgID: f.orgID, Name: "Analytics"})
	require.NoError(t, err)
	_, err = f.queries.CreateTeamMember(f.ctx, sqlc.CreateTeamMemberParams{TeamID: team.ID, UserID: f.userID, Role: "member"})
	require.NoError(t, err)
	require.NoError(t, api.Register(f.ctx, &Create{ContractId: contract.ID, TeamId: team.ID}))
	list, err := api.ListConsumer(f.ctx, contract.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, team.ID, list[0].ConsumerTeamID)
	require.Equal(t, team.Name, list[0].TeamDisplayName)
}

func TestGetConsumerApprover(t *testing.T) {
	f := newContractFixture(t)
	api := NewConsumer(testDB.Internal.Pool)
	contract, err := f.api.CreateContract(f.ctx, f.orgID, f.args)
	require.NoError(t, err)
	team, err := f.queries.CreateTeam(f.ctx, sqlc.CreateTeamParams{OrgID: f.orgID, Name: "Analytics"})
	require.NoError(t, err)
	registration, err := f.queries.CreateConsumerRegistration(f.ctx, sqlc.CreateConsumerRegistrationParams{
		ContractID: contract.ID, ConsumerTeamID: team.ID, Status: "pending",
	})
	require.NoError(t, err)
	pending, err := api.GetConsumer(f.ctx, registration.ID)
	require.NoError(t, err)
	require.Equal(t, team.Name, pending.TeamDisplayName)
	require.False(t, pending.ApprovedBy.Valid)
	require.False(t, pending.ApprovedByName.Valid)

	_, err = f.queries.UpdateConsumerRegistration(f.ctx, sqlc.UpdateConsumerRegistrationParams{
		ID: registration.ID, ApprovedBy: f.userID, ApprovedAt: registration.RegisteredAt, Status: "approved",
	})
	require.NoError(t, err)
	approved, err := api.GetConsumer(f.ctx, registration.ID)
	require.NoError(t, err)
	require.Equal(t, f.userID, approved.ApprovedBy)
	require.True(t, approved.ApprovedByName.Valid)
	require.Equal(t, "Producer", approved.ApprovedByName.String)
	require.Equal(t, registration.RegisteredAt, approved.ApprovedAt)
}

func TestConsumerOrganizationScopeAndDeregisterTeam(t *testing.T) {
	f := newContractFixture(t)
	other := newContractFixture(t)
	api := NewConsumer(testDB.Internal.Pool)
	model, err := f.api.CreateContract(f.ctx, f.orgID, f.args)
	require.NoError(t, err)
	request := Create{ContractId: model.ID, TeamId: other.args.TeamId}
	require.ErrorAs(t, api.Register(f.ctx, &request), new(*apperrors.BadRequestError))
	require.ErrorAs(t, api.Register(other.ctx, &request), new(*apperrors.BadRequestError))
	request.TeamId = f.args.TeamId
	require.ErrorAs(t, api.Register(f.ctx, &request), new(*apperrors.ForbiddenError))
	_, err = f.queries.CreateTeamMember(f.ctx, sqlc.CreateTeamMemberParams{TeamID: f.args.TeamId, UserID: f.userID, Role: "member"})
	require.NoError(t, err)
	require.NoError(t, api.Register(f.ctx, &request))
	list, err := api.ListConsumer(f.ctx, model.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	id := list[0].ID
	hidden, err := api.ListConsumer(other.ctx, model.ID)
	require.NoError(t, err)
	require.Empty(t, hidden)
	_, err = api.GetConsumer(other.ctx, id)
	require.ErrorAs(t, err, new(*apperrors.NotFoundError))
	require.ErrorAs(t, api.DeregisterTeam(f.ctx, model.ID, id), new(*apperrors.NotFoundError))
	require.ErrorAs(t, api.DeregisterTeam(other.ctx, model.ID, request.TeamId), new(*apperrors.NotFoundError))
	got, err := api.GetConsumer(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, "approved", got.Status)
	require.Equal(t, f.userID, got.ApprovedBy)
	require.True(t, got.ApprovedAt.Valid)
	// The same team can consume multiple contracts, and a contract can have multiple consumers.
	secondContract, err := f.api.CreateContract(f.ctx, f.orgID, f.args)
	require.NoError(t, err)
	secondTeam, err := f.queries.CreateTeam(f.ctx, sqlc.CreateTeamParams{OrgID: f.orgID, Name: "Analytics"})
	require.NoError(t, err)
	neighbors := []Create{
		{ContractId: secondContract.ID, TeamId: request.TeamId},
		{ContractId: model.ID, TeamId: secondTeam.ID},
	}
	for _, neighbor := range neighbors {
		require.NoError(t, api.Register(f.ctx, &neighbor))
	}

	require.NoError(t, api.DeregisterTeam(f.ctx, model.ID, request.TeamId))
	for _, neighbor := range neighbors {
		registration, err := f.queries.GetConsumerRegistrationByContractAndTeam(f.ctx, sqlc.GetConsumerRegistrationByContractAndTeamParams{
			ContractID: neighbor.ContractId, ConsumerTeamID: neighbor.TeamId,
		})
		require.NoError(t, err)
		require.Equal(t, "approved", registration.Status)
	}
	got, err = api.GetConsumer(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, "deregistered", got.Status)
}
