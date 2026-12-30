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
	e.mustCall(t, hq, http.StatusForbidden, "PATCH", "/api/review/users/"+itoa(hq.ID)+"/legal-name", body, nil)
	e.mustCall(t, admin, http.StatusForbidden, "PATCH", "/api/review/users/"+itoa(admin.ID)+"/legal-name", body, nil)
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

	// Signing in with Hack Club Auth again doesn't undo the correction, but
	// remembers the names it sent so the correction can be undone.
	refreshed, err := e.queries.UpsertUserFromHCA(ctx, db.UpsertUserFromHCAParams{
		HcaID: maker.HcaID, SlackID: maker.SlackID, Email: maker.Email, Name: "HCA Name",
		FirstName: "HCA", LastName: "Name",
	})
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.FirstName != "Ada" || refreshed.LastName != "Lovelace" || refreshed.HcaFirstName != "HCA" || refreshed.HcaLastName != "Name" {
		t.Errorf("HCA upsert changed legal name or HCA names: %+v", refreshed)
	}

	e.mustCall(t, admin, http.StatusOK, "PATCH", path, map[string]any{"first_name": "Countess", "last_name": "Lovelace"}, &got)
	e.mustCall(t, plain, http.StatusForbidden, "DELETE", path, nil, nil)
	e.mustCall(t, hq, http.StatusForbidden, "DELETE", "/api/review/users/"+itoa(hq.ID)+"/legal-name", nil, nil)
	e.mustCall(t, hq, http.StatusOK, "DELETE", path, nil, &got)
	if got.FirstName != "HCA" || got.LastName != "Name" || got.LegalNameCustomized {
		t.Errorf("after reset: %+v", got)
	}
	// Now Hack Club Auth can update the legal name again.
	refreshed, err = e.queries.UpsertUserFromHCA(ctx, db.UpsertUserFromHCAParams{
		HcaID: maker.HcaID, SlackID: maker.SlackID, Email: maker.Email, Name: "Hedy Name",
		FirstName: "Hedy", LastName: "Name",
	})
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.FirstName != "Hedy" || refreshed.LastName != "Name" || refreshed.LegalNameCustomized {
		t.Errorf("HCA upsert after reset: %+v", refreshed)
	}

	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"first_name": "", "last_name": "Lovelace"}, nil)
	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"first_name": "Ada", "last_name": ""}, nil)
	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"first_name": strings.Repeat("a", 51), "last_name": "Lovelace"}, nil)
	e.mustCall(t, hq, http.StatusNotFound, "PATCH", "/api/review/users/999999999/legal-name", body, nil)
	e.mustCall(t, hq, http.StatusNotFound, "DELETE", "/api/review/users/999999999/legal-name", nil, nil)
}

func TestEditingProjectAndLegalNameIsAtomic(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	hq := e.newStageReviewer(t, "UHQATOMIC", false, false, true)
	plain := e.newStageReviewer(t, "UREVATOMIC", true, false, false)
	maker, submissionID := e.shipFor(t, "UMAKERATOMIC", 3)
	projectID := e.projectOf(t, submissionID)
	path := "/api/review/projects/" + itoa(projectID)
	if _, err := e.pool.Exec(ctx, `update users set first_name = 'Old', last_name = 'Name', hca_first_name = 'Hca', hca_last_name = 'Name' where id = $1`, maker.ID); err != nil {
		t.Fatal(err)
	}

	// A bad project field rejects the whole request; the legal name stays put.
	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{
		"screenshot_url": "", "first_name": "New", "last_name": "Name",
	}, nil)
	var first, last string
	var customized bool
	if err := e.pool.QueryRow(ctx, `select first_name, last_name, legal_name_customized from users where id = $1`, maker.ID).Scan(&first, &last, &customized); err != nil {
		t.Fatal(err)
	}
	if first != "Old" || last != "Name" || customized {
		t.Errorf("after failed request: %q %q customized %v", first, last, customized)
	}

	// A valid request saves the project details and name together.
	e.mustCall(t, hq, http.StatusOK, "PATCH", path, map[string]any{
		"demo_url": "https://example.com/demo", "screenshot_url": "https://example.com/shot.png",
		"first_name": "New", "last_name": "Name",
	}, nil)
	if err := e.pool.QueryRow(ctx, `select first_name, last_name, legal_name_customized from users where id = $1`, maker.ID).Scan(&first, &last, &customized); err != nil {
		t.Fatal(err)
	}
	if first != "New" || last != "Name" || !customized {
		t.Errorf("after combined edit: %q %q customized %v", first, last, customized)
	}

	// Non-HQ reviewers can't change the name, even with valid project fields.
	e.mustCall(t, plain, http.StatusForbidden, "PATCH", path, map[string]any{
		"demo_url": "https://example.com/other", "first_name": "Nope", "last_name": "Nope",
	}, nil)

	// Reset restores Hack Club Auth's names in the same transaction.
	e.mustCall(t, hq, http.StatusOK, "PATCH", path, map[string]any{
		"demo_url": "https://example.com/demo", "screenshot_url": "https://example.com/shot.png", "reset_legal_name": true,
	}, nil)
	if err := e.pool.QueryRow(ctx, `select first_name, last_name, legal_name_customized from users where id = $1`, maker.ID).Scan(&first, &last, &customized); err != nil {
		t.Fatal(err)
	}
	if first != "Hca" || last != "Name" || customized {
		t.Errorf("after reset: %q %q customized %v", first, last, customized)
	}

	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{
		"first_name": "New", "last_name": "Name", "reset_legal_name": true,
	}, nil)
	e.mustCall(t, hq, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{
		"first_name": "New",
	}, nil)
}
