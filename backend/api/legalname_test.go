package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/scherepi/crossroads-backend/db"
)

func TestHQCanCorrectLegalName(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	maker := e.newUser(t, "UMAKERLEGAL")
	if _, err := e.pool.Exec(ctx, `update users set first_name = 'Wrong', last_name = 'Name' where id = $1`, maker.ID); err != nil {
		t.Fatal(err)
	}
	path := "/api/review/users/" + itoa(maker.ID) + "/legal-name"
	body := map[string]any{"first_name": "Ada", "last_name": "Lovelace"}

	participant := e.newUser(t, "UPARTLEGAL")
	plain := e.newStageReviewer(t, "UPLAINLEGAL", true, false, false)
	hq := e.newStageReviewer(t, "UHQLEGAL", false, false, true)
	admin := e.newAdmin(t)

	e.mustCall(t, participant, http.StatusForbidden, "PATCH", path, body, nil)
	e.mustCall(t, plain, http.StatusForbidden, "PATCH", path, body, nil)
	if status := e.call(t, nil, "PATCH", path, body, nil); status != http.StatusUnauthorized {
		t.Errorf("signed-out PATCH: got %d, want 401", status)
	}

	var got struct {
		FirstName           string `json:"first_name"`
		LastName            string `json:"last_name"`
		LegalNameCustomized bool   `json:"legal_name_customized"`
	}
	e.mustCall(t, hq, http.StatusOK, "PATCH", path, map[string]any{"first_name": "  Ada   ", "last_name": "Lovelace"}, &got)
	if got.FirstName != "Ada" || got.LastName != "Lovelace" || !got.LegalNameCustomized {
		t.Errorf("response: %+v", got)
	}
	var first, last string
	var customized bool
	if err := e.pool.QueryRow(ctx, `select first_name, last_name, legal_name_customized from users where id = $1`, maker.ID).Scan(&first, &last, &customized); err != nil {
		t.Fatal(err)
	}
	if first != "Ada" || last != "Lovelace" || !customized {
		t.Errorf("saved %q %q customized %v", first, last, customized)
	}

	// Signing in with Hack Club Auth again doesn't undo the correction.
	refreshed, err := e.queries.UpsertUserFromHCA(ctx, db.UpsertUserFromHCAParams{
		HcaID: maker.HcaID, SlackID: maker.SlackID, Email: maker.Email, Name: "HCA Name",
		FirstName: "HCA", LastName: "Name",
	})
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.FirstName != "Ada" || refreshed.LastName != "Lovelace" {
		t.Errorf("HCA upsert changed legal name to %q %q", refreshed.FirstName, refreshed.LastName)
	}

	e.mustCall(t, admin, http.StatusOK, "PATCH", path, map[string]any{"first_name": "Countess", "last_name": "Lovelace"}, &got)
	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"first_name": "", "last_name": "Lovelace"}, nil)
	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"first_name": "Ada", "last_name": ""}, nil)
	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"first_name": strings.Repeat("a", 51), "last_name": "Lovelace"}, nil)
	e.mustCall(t, hq, http.StatusNotFound, "PATCH", "/api/review/users/999999999/legal-name", body, nil)
}
