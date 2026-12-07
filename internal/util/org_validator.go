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
package util

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/ratifydata/ratify/internal/apperrors"
)

// contextUUID accepts IDs supplied by both JWT and API key authentication.
func contextUUID(value any) (pgtype.UUID, bool) {
	switch id := value.(type) {
	case pgtype.UUID:
		return id, true
	case uuid.UUID:
		return pgtype.UUID{Bytes: id, Valid: id != uuid.Nil}, true
	default:
		return pgtype.UUID{}, false
	}
}

func ValidateOrgId(ctx context.Context) (pgtype.UUID, error) {
	orgID, ok := contextUUID(ctx.Value("OrgID"))
	if !ok {
		slog.Error("OrgID missing from context")
		return pgtype.UUID{}, &apperrors.BadRequestError{Err: fmt.Errorf("OrgID missing from context")}
	}
	if !orgID.Valid {
		slog.Error("Invalid orgId")
		return pgtype.UUID{}, &apperrors.BadRequestError{Err: errors.New("OrgID not valid")}
	}
	return orgID, nil

}

func ValidateUserId(ctx context.Context) (pgtype.UUID, error) {
	userID, ok := contextUUID(ctx.Value("UserID"))
	if !ok {
		slog.Error("UserID missing from context")
		return pgtype.UUID{}, &apperrors.BadRequestError{Err: fmt.Errorf("UserID missing from context")}
	}
	if !userID.Valid {
		slog.Error("UserID not valid")
		return pgtype.UUID{}, &apperrors.BadRequestError{Err: errors.New("UserID not valid")}
	}
	return userID, nil
}
