package api

import (
	"encoding/json"
	"net/http"

	"github.com/ratifydata/ratify/internal/proposal"
)

func draftProposal(api *proposal.Proposal) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(w, r, "id")
		if !valid {
			return
		}
		var draft proposal.DraftProposal
		if err := json.NewDecoder(r.Body).Decode(&draft); err != nil {
			writeJSONResponse(w, http.StatusBadRequest, Response{Status: "error", Message: "invalid request body"})
			return
		}
		draft.ContractID = id
		result, err := api.DraftProposal(r.Context(), &draft)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusCreated, Response{Status: "ok", Body: result})
	}
}
