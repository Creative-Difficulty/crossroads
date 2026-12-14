package api

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

type starsJSON struct {
	Stars   int64 `json:"stars"`
	Starred bool  `json:"starred"`
}

// starProfile is PUT /people/{userID}/star {starred}: gives someone's profile
// the viewer's star, or takes it back. Only a profile they can see
// (profileVisible), and never their own. Answers with the profile's stars.
func (a *API) starProfile(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
	id, ok := idParam(w, r, "userID")
	if !ok {
		return
	}
	var body struct {
		Starred bool `json:"starred"`
	}
	if !decode(w, r, &body) {
		return
	}
	if id == viewer.ID {
		respond.Error(w, http.StatusUnprocessableEntity, "You can't star your own profile.")
		return
	}
	person, err := a.Queries.GetUser(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !profileVisible(viewer, person) {
		respond.Error(w, http.StatusNotFound, "There's nobody here.")
		return
	} else if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if body.Starred {
		err = a.Queries.StarProfile(r.Context(), db.StarProfileParams{UserID: id, StarrerID: viewer.ID})
	} else {
		err = a.Queries.UnstarProfile(r.Context(), db.UnstarProfileParams{UserID: id, StarrerID: viewer.ID})
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	stars, err := a.Queries.ProfileStars(r.Context(), db.ProfileStarsParams{UserID: id, ViewerID: viewer.ID})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, starsJSON{Stars: stars.Stars, Starred: stars.Starred})
}
