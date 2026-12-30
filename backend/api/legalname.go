package api

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

type legalNameJSON struct {
	FirstName           string `json:"first_name"`
	LastName            string `json:"last_name"`
	LegalNameCustomized bool   `json:"legal_name_customized"`
}

func respondLegalName(w http.ResponseWriter, user db.User) {
	respond.JSON(w, http.StatusOK, legalNameJSON{user.FirstName, user.LastName, user.LegalNameCustomized})
}

func (a *API) legalNameTarget(w http.ResponseWriter, r *http.Request) (int64, bool) {
	reviewer := auth.User(r.Context())
	if !permissionsOf(reviewer).HQReview {
		respond.Error(w, http.StatusForbidden, "Only HQ reviewers can change a maker's legal name.")
		return 0, false
	}
	userID, ok := idParam(w, r, "userID")
	if !ok {
		return 0, false
	}
	if userID == reviewer.ID {
		respond.Error(w, http.StatusForbidden, "You can't change your own legal name from here.")
		return 0, false
	}
	return userID, true
}

// reviewerSetLegalName is PATCH /review/users/{userID}/legal-name
// {"first_name": "...", "last_name": "..."}: corrects a maker's legal name
// for the Unified YSWS DB and fulfilment. Only reviewers with HQ sign-off
// (and admins) can do it, and Hack Club Auth sign-ins keep the correction.
func (a *API) reviewerSetLegalName(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.legalNameTarget(w, r)
	if !ok {
		return
	}
	var body struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	if !decode(w, r, &body) {
		return
	}
	first, ok := auth.CleanName(body.FirstName)
	if !ok {
		respond.Error(w, http.StatusUnprocessableEntity, "Enter a first name under 50 characters.")
		return
	}
	last, ok := auth.CleanName(body.LastName)
	if !ok {
		respond.Error(w, http.StatusUnprocessableEntity, "Enter a last name under 50 characters.")
		return
	}
	user, err := a.Queries.SetUserLegalName(r.Context(), db.SetUserLegalNameParams{ID: userID, FirstName: first, LastName: last})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That user doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respondLegalName(w, user)
}

// reviewerResetLegalName is DELETE /review/users/{userID}/legal-name: undo a
// correction and use the legal names Hack Club Auth last sent again.
func (a *API) reviewerResetLegalName(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.legalNameTarget(w, r)
	if !ok {
		return
	}
	user, err := a.Queries.ResetUserLegalName(r.Context(), userID)
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That user doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respondLegalName(w, user)
}
