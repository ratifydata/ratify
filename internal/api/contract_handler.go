// Copyright (C) 2026 Ratify Data
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published
// by the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.
package api

import (
	"encoding/json"
	"net/http"

	"github.com/ratifydata/ratify/internal/contract"
)

func createContract(c *contract.ContractApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var params contract.ContractParams
		if json.NewDecoder(r.Body).Decode(&params) != nil {
			writeJSONResponse(w, http.StatusBadRequest, Response{Status: "error", Message: "invalid request body"})
			return
		}

		res, err := c.InitContract(r.Context(), params)
		if err != nil {
			writeHTTPError(w, err)
			return
		}

		writeJSONResponse(w, http.StatusCreated, Response{Status: "ok", Body: res})
	}
}

func activateContract(c *contract.ContractApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(w, r, "id")
		if !valid {
			return
		}
		result, err := c.ActivateContract(r.Context(), contract.ActivateContract{
			ID: id,
		})
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok", Body: result})
	}
}

func getContract(c *contract.ContractApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(w, r, "id")
		if !valid {
			return
		}
		res, err := c.GetContract(r.Context(), id)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok", Body: res})
	}
}

func listContracts(c *contract.ContractApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contracts, err := c.ListContracts(r.Context(), r.URL.Query().Get("status"))
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok", Body: contracts})
	}
}

func deprecateContract(c *contract.ContractApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(w, r, "id")
		if !valid {
			return
		}
		if err := c.DeprecateContract(r.Context(), id); err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok"})
	}
}

func registerConsumer(c *contract.ConsumerApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contractID, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var params contract.Create
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil || !params.TeamId.Valid {
			writeJSONResponse(w, http.StatusBadRequest, Response{Status: "error", Message: "expected a JSON object with a valid team_id"})
			return
		}
		params.ContractId = contractID
		if err := c.Register(r.Context(), &params); err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusCreated, Response{Status: "ok"})
	}
}

func listConsumers(c *contract.ConsumerApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contractID, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		consumers, err := c.ListConsumer(r.Context(), contractID)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok", Body: consumers})
	}
}

func getConsumer(c *contract.ConsumerApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contractID, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		consumerID, ok := pathID(w, r, "consumer_id")
		if !ok {
			return
		}
		consumer, err := c.GetConsumer(r.Context(), consumerID)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		if consumer.ContractID != contractID {
			writeJSONResponse(w, http.StatusNotFound, Response{Status: "error", Message: "consumer registration not found"})
			return
		}
		writeJSONResponse(w, http.StatusOK, Response{Status: "ok", Body: consumer})
	}
}

func approveConsumer(c *contract.ConsumerApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contractID, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		consumerID, ok := pathID(w, r, "consumer_id")
		if !ok {
			return
		}
		var body struct {
			Approved *bool  `json:"approved"`
			Reason   string `json:"reason"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Approved == nil {
			writeJSONResponse(w, http.StatusBadRequest, Response{Status: "error", Message: "approved must be a boolean"})
			return
		}
		err := c.ApproveConsumer(r.Context(), &contract.ApproveConsumer{
			ContractID: contractID, ConsumerId: consumerID,
			Approved: *body.Approved, Reason: body.Reason,
		})
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func deregisterConsumer(c *contract.ConsumerApi) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contractID, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		teamID, ok := pathID(w, r, "teamId")
		if !ok {
			return
		}
		if err := c.DeregisterTeam(r.Context(), contractID, teamID); err != nil {
			writeHTTPError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
