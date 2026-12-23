package api

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/ratifydata/ratify/internal/proposal"
)

func draftProposal(api *proposal.Proposal) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var draft proposal.DraftProposal
		if err := json.NewDecoder(r.Body).Decode(&draft); err != nil {
			writeJSONResponse(w, http.StatusBadRequest, Response{Status: "error", Message: "invalid request body"})
			return
		}
		result, err := api.DraftProposal(r.Context(), &draft)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusCreated, Response{Status: "ok", Body: result})
	}
}

func listProposals(api *proposal.Proposal) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var contractID pgtype.UUID
		if value := query.Get("contractId"); value != "" {
			if err := contractID.Scan(value); err != nil {
				writeJSONResponse(w, http.StatusBadRequest, Response{Status: "error", Message: "invalid contractId"})
				return
			}
		}
		result, err := api.ListProposals(r.Context(), query.Get("status"), contractID)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok", Body: result})
	}
}

func getProposal(api *proposal.Proposal) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(w, r, "id")
		if !valid {
			return
		}
		result, err := api.GetProposal(r.Context(), id)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok", Body: result})
	}
}

func submitProposalResponse(api *proposal.Response) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(w, r, "id")
		if !valid {
			return
		}
		var request proposal.ApprovalRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			writeJSONResponse(w, http.StatusBadRequest, Response{Status: "error", Message: "invalid request body"})
			return
		}
		request.ProposalID = id
		if err := api.Approval(r.Context(), &request); err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok"})
	}
}
