package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/ratifydata/ratify/internal/auth"
	"github.com/ratifydata/ratify/internal/config"
	"github.com/ratifydata/ratify/internal/proposal"

	sqlc "github.com/ratifydata/ratify/internal/db/generated"
	"github.com/ratifydata/ratify/internal/testutil"
	"github.com/stretchr/testify/require"
)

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
	q := sqlc.New(db.Internal.Pool)
	ctx := t.Context()
	org, err := q.CreateOrganization(ctx, sqlc.CreateOrganizationParams{Name: "Drafts", Slug: "drafts"})
	require.NoError(t, err)
	user, err := q.CreateUser(ctx, sqlc.CreateUserParams{OrgID: org.ID, Email: "producer@example.com", IsActive: true})
	require.NoError(t, err)
	team, err := q.CreateTeam(ctx, sqlc.CreateTeamParams{OrgID: org.ID, Name: "Producers"})
	require.NoError(t, err)
	connection, err := q.CreateDatabaseConnection(ctx, sqlc.CreateDatabaseConnectionParams{
		OrgID: org.ID, PasswordEncrypted: []byte("encrypted"), Nonce: []byte("nonce"),
	})
	require.NoError(t, err)
	params := sqlc.CreateContractParams{OrgID: org.ID, ConnectionID: connection.ID, ProducerTeamID: team.ID, Status: "draft"}
	inactive, err := q.CreateContract(ctx, params)
	require.NoError(t, err)
	params.Status = "active"
	active, err := q.CreateContract(ctx, params)
	require.NoError(t, err)
	ctx = context.WithValue(context.WithValue(ctx, "OrgID", org.ID), "UserID", user.ID)
	handler := draftProposal(proposal.New(db.Internal.Pool))
	draft := proposal.DraftProposal{ContractID: inactive.ID, Title: "Update orders", Deadline: time.Now().Add(48 * time.Hour),
		Changes: []proposal.Change{{ChangeType: "add_column", AffectedElement: "note"}, {ChangeType: "remove_column", AffectedElement: "old_note"}}}
	post := func(id pgtype.UUID, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/contracts/"+id.String()+"/proposals", bytes.NewReader(body)).WithContext(ctx)
		r.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}
	body, err := json.Marshal(draft)
	require.NoError(t, err)
	require.Equal(t, http.StatusConflict, post(inactive.ID, body).Code)
	draft.ContractID = active.ID
	for _, remaining := range []time.Duration{23 * time.Hour, 31 * 24 * time.Hour} {
		draft.Deadline = time.Now().Add(remaining)
		body, err = json.Marshal(draft)
		require.NoError(t, err)
		require.Equal(t, http.StatusUnprocessableEntity, post(active.ID, body).Code)
	}
	draft.Deadline = time.Now().Add(48 * time.Hour)
	body, err = json.Marshal(draft)
	require.NoError(t, err)
	rec := post(active.ID, body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var response struct {
		Body struct {
			ID      pgtype.UUID      `json:"id"`
			Status  string           `json:"status"`
			Changes []map[string]any `json:"changes"`
		} `json:"body"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.Equal(t, "approved", response.Body.Status)
	require.Len(t, response.Body.Changes, 2)
	require.Equal(t, "additive", response.Body.Changes[0]["classification"])
	require.Equal(t, "breaking", response.Body.Changes[1]["classification"])
	proposals, err := q.ListProposalsByContract(ctx, active.ID)
	require.NoError(t, err)
	require.Len(t, proposals, 1)
	approved := proposals[0]
	require.Equal(t, approved.ID, response.Body.ID)
	require.Equal(t, "approved", approved.Status)
	require.True(t, approved.ResolvedAt.Valid)
	require.True(t, approved.RequiresUnanimousApproval)
	changes, err := q.ListProposalChangesByProposal(ctx, approved.ID)
	require.NoError(t, err)
	require.Len(t, changes, 2)
	require.Equal(t, "additive", changes[0].Classification)
	require.Equal(t, "breaking", changes[1].Classification)
	events, err := q.ListAuditEventsByOrg(ctx, org.ID)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "proposal.raised", events[0].EventType)
	require.Equal(t, approved.ID, events[0].EntityID)
	require.Equal(t, user.ID, events[0].ActorUserID)

	consumer, err := q.CreateTeam(ctx, sqlc.CreateTeamParams{OrgID: org.ID, Name: "Consumers"})
	require.NoError(t, err)
	_, err = q.CreateConsumerRegistration(ctx, sqlc.CreateConsumerRegistrationParams{
		ContractID: active.ID, ConsumerTeamID: consumer.ID, Status: "approved",
	})
	require.NoError(t, err)
	draft.Changes = draft.Changes[:1]
	body, err = json.Marshal(draft)
	require.NoError(t, err)
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- post(active.ID, body).Code }()
	}
	require.ElementsMatch(t, []int{http.StatusCreated, http.StatusConflict}, []int{<-results, <-results})
	proposals, err = q.ListProposalsByContract(ctx, active.ID)
	require.NoError(t, err)
	require.Len(t, proposals, 2)
	require.Equal(t, "open", proposals[0].Status)
	require.False(t, proposals[0].ResolvedAt.Valid)
	require.False(t, proposals[0].RequiresUnanimousApproval)
}

func TestProposalReadRoutes(t *testing.T) {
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
	q := sqlc.New(db.Internal.Pool)
	ctx := t.Context()
	org, err := q.CreateOrganization(ctx, sqlc.CreateOrganizationParams{Name: "Drafts", Slug: "drafts"})
	require.NoError(t, err)
	user, err := q.CreateUser(ctx, sqlc.CreateUserParams{OrgID: org.ID, Email: "producer@example.com", IsActive: true})
	require.NoError(t, err)
	team, err := q.CreateTeam(ctx, sqlc.CreateTeamParams{OrgID: org.ID, Name: "Producers"})
	require.NoError(t, err)
	connection, err := q.CreateDatabaseConnection(ctx, sqlc.CreateDatabaseConnectionParams{
		OrgID: org.ID, PasswordEncrypted: []byte("encrypted"), Nonce: []byte("nonce"),
	})
	require.NoError(t, err)
	contract, err := q.CreateContract(ctx, sqlc.CreateContractParams{
		OrgID: org.ID, ProducerTeamID: team.ID, ConnectionID: connection.ID, Status: "active",
	})
	require.NoError(t, err)
	created, err := q.CreateProposal(ctx, sqlc.CreateProposalParams{
		ContractID: contract.ID, RaisedBy: user.ID, Status: "open",
		Deadline: pgtype.Timestamptz{Time: time.Now().Add(48 * time.Hour), Valid: true},
	})
	require.NoError(t, err)
	cfg := &config.Config{JWTSecret: "proposal-test-secret"}
	router := NewRouter(db.Internal.Pool, cfg)
	token, err := auth.GenerateJWT(uuid.UUID(user.ID.Bytes), uuid.UUID(org.ID.Bytes), cfg.JWTSecret)
	require.NoError(t, err)
	get := func(suffix string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/proposals"+suffix, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
		return rec
	}

	for _, query := range []string{"", "?status=open", "?contractId=" + contract.ID.String(), "?status=open&contractId=" + contract.ID.String()} {
		var response struct{ Body []proposal.ProposalModel }
		require.NoError(t, json.Unmarshal(get(query, http.StatusOK).Body.Bytes(), &response))
		require.Len(t, response.Body, 1)
		require.Equal(t, created.ID, response.Body[0].ID)
	}
	for _, query := range []string{"?status=approved", "?contractId=" + uuid.NewString()} {
		assertTeamResponse(t, get(query, http.StatusOK), http.StatusOK, Response{Status: "ok", Body: []proposal.ProposalModel{}})
	}
	var detail struct{ Body proposal.GetProposalModel }
	require.NoError(t, json.Unmarshal(get("/"+created.ID.String(), http.StatusOK).Body.Bytes(), &detail))
	require.Equal(t, created.ID, detail.Body.ID)
	require.NotNil(t, detail.Body.Changes)
	require.NotNil(t, detail.Body.Responses)
	get("?contractId=invalid", http.StatusBadRequest)
	get("/invalid", http.StatusBadRequest)
	get("/"+uuid.NewString(), http.StatusNotFound)

	t.Run("submit and revise team response", func(t *testing.T) {
		consumer, err := q.CreateTeam(ctx, sqlc.CreateTeamParams{OrgID: org.ID, Name: "Analytics"})
		require.NoError(t, err)
		_, err = q.CreateConsumerRegistration(ctx, sqlc.CreateConsumerRegistrationParams{
			ContractID: contract.ID, ConsumerTeamID: consumer.ID, Status: "approved",
		})
		require.NoError(t, err)
		post := func(fields string, want int) {
			t.Helper()
			body := `{"team_id":"` + consumer.ID.String() + `",` + fields + `}`
			req := httptest.NewRequest(http.MethodPost, "/api/v1/proposals/"+created.ID.String()+"/responses", bytes.NewBufferString(body))
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, want, rec.Code, rec.Body.String())
		}
		read := func() sqlc.ConsumerResponse {
			t.Helper()
			row, err := q.GetConsumerResponseByProposalAndTeam(ctx, sqlc.GetConsumerResponseByProposalAndTeamParams{
				ProposalID: created.ID, ConsumerTeamID: consumer.ID,
			})
			require.NoError(t, err)
			return row
		}
		post(`"response_type":"accepted"`, http.StatusForbidden)
		_, err = q.CreateTeamMember(ctx, sqlc.CreateTeamMemberParams{TeamID: consumer.ID, UserID: user.ID, Role: "member"})
		require.NoError(t, err)
		post(`"approved":true`, http.StatusBadRequest)
		post(`"response_type":"unknown"`, http.StatusBadRequest)
		post(`"response_type":"rejected","reason":"missing column"`, http.StatusOK)
		rejected := read()
		require.Equal(t, "rejected", rejected.ResponseType.String)
		require.Equal(t, "missing column", rejected.RejectionReason.String)
		post(`"response_type":"migration_requested","migration_days_requested":5,"migration_notes":"backfill"`, http.StatusOK)
		migration := read()
		require.Equal(t, "migration_requested", migration.ResponseType.String)
		require.False(t, migration.RejectionReason.Valid)
		require.Equal(t, int32(5), migration.MigrationDaysRequested.Int32)
		require.Equal(t, "backfill", migration.MigrationNotes.String)
		post(`"response_type":"accepted"`, http.StatusOK)
		accepted := read()
		require.Equal(t, rejected.ID, accepted.ID)
		require.True(t, accepted.RespondedAt.Valid)
		require.False(t, accepted.MigrationDaysRequested.Valid)
		require.False(t, accepted.MigrationNotes.Valid)
		_, err = q.RemoveTeamMember(ctx, sqlc.RemoveTeamMemberParams{TeamID: consumer.ID, UserID: user.ID})
		require.NoError(t, err)
		post(`"response_type":"rejected"`, http.StatusForbidden)
		require.Equal(t, "accepted", read().ResponseType.String)
	})
}
