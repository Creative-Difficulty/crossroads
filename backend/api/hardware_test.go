package api_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

type hardwareProject struct {
	Hardware bool    `json:"hardware"`
	Category *string `json:"category"`
}

func TestHardwareProjects(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	user := e.newUser(t, "U1")

	// A hardware project ships without a category, and can't be given one.
	body := projectNamed("stand", "ht-stand")
	body["repo_url"] = "https://github.com/dev-example/cad-stand"
	body["hardware"] = true
	delete(body, "category")
	p := e.createProject(t, user, body)
	path := "/api/projects/" + itoa(p.ID)
	var got hardwareProject
	e.mustCall(t, user, http.StatusOK, "GET", path, nil, &got)
	if !got.Hardware || got.Category != nil {
		t.Fatalf("a new hardware project: %+v", got)
	}
	var problem apiError
	if status := e.call(t, user, "PATCH", path, map[string]any{"category": "game"}, &problem); status != http.StatusUnprocessableEntity || !strings.Contains(problem.Error, "don't have a category") {
		t.Errorf("giving a hardware project a category: got %d %q", status, problem.Error)
	}

	// Shipping works out that its repo is only CAD.
	e.submitHours(t, user, "U1", p, "ht-stand", 3600)
	e.mustCall(t, user, http.StatusOK, "GET", path, nil, &got)
	if !got.Hardware || got.Category == nil || *got.Category != "cad" {
		t.Errorf("after shipping a CAD-only repo: %+v", got)
	}

	// A board with firmware isn't.
	body = projectNamed("board", "ht-board")
	body["repo_url"] = "https://github.com/dev-example/pcb-board"
	body["hardware"] = true
	delete(body, "category")
	board := e.createProject(t, user, body)
	e.submitHours(t, user, "U1", board, "ht-board", 3600)
	e.mustCall(t, user, http.StatusOK, "GET", "/api/projects/"+itoa(board.ID), nil, &got)
	if !got.Hardware || got.Category != nil {
		t.Errorf("after shipping a board: %+v", got)
	}

	// Switching either way clears the category.
	body = projectNamed("racer", "ht-racer")
	body["category"] = "game"
	racer := e.createProject(t, user, body)
	racerPath := "/api/projects/" + itoa(racer.ID)
	e.mustCall(t, user, http.StatusOK, "PATCH", racerPath, map[string]any{"hardware": true}, &got)
	if !got.Hardware || got.Category != nil {
		t.Errorf("after switching to hardware: %+v", got)
	}
	e.mustCall(t, user, http.StatusOK, "PATCH", racerPath, map[string]any{"hardware": false, "category": "cli"}, &got)
	if got.Hardware || got.Category == nil || *got.Category != "cli" {
		t.Errorf("after switching back with a category: %+v", got)
	}
}

func TestHardwareQueue(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	ana := e.newStageReviewer(t, "UANA", true, false, false)
	software, softwareProject := e.shipCategorized(t, "U1", "game")
	shipHardware := func(slackID, repo string) (ship, project int64) {
		t.Helper()
		user := e.newUser(t, slackID)
		body := projectNamed("p-"+slackID, "ht-"+slackID)
		body["repo_url"] = "https://github.com/dev-example/" + repo
		body["hardware"] = true
		delete(body, "category")
		p := e.createProject(t, user, body)
		return e.submitHours(t, user, slackID, p, "ht-"+slackID, 3600), p.ID
	}
	board, boardProject := shipHardware("U2", "pcb-board")
	stand, _ := shipHardware("U3", "cad-stand")

	type queue struct {
		Counts map[string]int `json:"counts"`
		Items  []struct {
			ID int64 `json:"id"`
			hardwareProject
		} `json:"items"`
	}
	ids := func(stage string) []int64 {
		t.Helper()
		var q queue
		e.mustCall(t, ana, http.StatusOK, "GET", "/api/review/queue?stage="+stage, nil, &q)
		var out []int64
		for _, item := range q.Items {
			if item.Hardware != (stage == "hardware") {
				t.Errorf("ship %d in the %s queue: hardware %v", item.ID, stage, item.Hardware)
			}
			out = append(out, item.ID)
		}
		return out
	}
	if got := ids("review"); !slices.Equal(got, []int64{software}) {
		t.Errorf("the review queue: %v, want just the software ship %d", got, software)
	}
	if got := ids("hardware"); !slices.Equal(got, []int64{board, stand}) {
		t.Errorf("the hardware queue: %v, want %v", got, []int64{board, stand})
	}
	var q queue
	e.mustCall(t, ana, http.StatusOK, "GET", "/api/review/queue?stage=fraud", nil, &q)
	if q.Counts["review"] != 1 || q.Counts["hardware"] != 2 {
		t.Errorf("counts: %v", q.Counts)
	}

	// Next keeps to the queue it's asked for, and CAD is a category there.
	next := func(body map[string]any) int64 {
		t.Helper()
		var got struct {
			SubmissionID int64 `json:"submission_id"`
		}
		if status := e.call(t, ana, "POST", "/api/review/next", body, &got); status == http.StatusNoContent {
			return 0
		} else if status != http.StatusOK {
			t.Fatalf("Next with %v: got %d", body, status)
		}
		e.mustCall(t, ana, http.StatusNoContent, "DELETE", "/api/review/submissions/"+itoa(got.SubmissionID)+"/claim", nil, nil)
		return got.SubmissionID
	}
	if got := next(map[string]any{"stage": "review"}); got != software {
		t.Errorf("Next in review: got %d, want %d", got, software)
	}
	if got := next(map[string]any{"stage": "hardware"}); got != board {
		t.Errorf("Next in hardware: got %d, want the oldest, %d", got, board)
	}
	if got := next(map[string]any{"stage": "hardware", "categories": []string{"cad"}}); got != stand {
		t.Errorf("Next in CAD: got %d, want %d", got, stand)
	}
	if got := next(map[string]any{"stage": "review", "categories": []string{"cad"}}); got != 0 {
		t.Errorf("Next in software CAD: got %d, want nothing", got)
	}

	// A reviewer moves a ship that's in the wrong queue, and its maker is
	// told. Moving it clears its category.
	path := "/api/review/projects/" + itoa(softwareProject)
	var moved hardwareProject
	e.mustCall(t, ana, http.StatusOK, "PATCH", path, map[string]any{"hardware": true}, &moved)
	if !moved.Hardware || moved.Category != nil {
		t.Errorf("after moving to hardware: %+v", moved)
	}
	if got := ids("hardware"); !slices.Contains(got, software) {
		t.Errorf("the hardware queue after the move: %v", got)
	}
	e.mustCall(t, ana, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"category": "cad"}, nil)
	e.mustCall(t, ana, http.StatusOK, "PATCH", path, map[string]any{"hardware": false, "category": "game"}, &moved)
	if moved.Hardware || moved.Category == nil || *moved.Category != "game" {
		t.Errorf("after moving back: %+v", moved)
	}
	var detail reviewDetail
	e.mustCall(t, ana, http.StatusOK, "GET", "/api/review/submissions/"+itoa(software), nil, &detail)
	var notes []string
	for _, ev := range detail.Events {
		if ev.Kind == "comment" && ev.Message != nil {
			notes = append(notes, *ev.Message)
		}
	}
	if want := []string{
		"A reviewer changed the project to Hardware (it was Software).",
		"A reviewer changed the project to Software (it was Hardware) and the category to Game.",
	}; !slices.Equal(notes, want) {
		t.Errorf("notes to the maker: %q", notes)
	}

	// A board moved to software has no category until a reviewer picks one.
	e.mustCall(t, ana, http.StatusOK, "PATCH", "/api/review/projects/"+itoa(boardProject), map[string]any{"hardware": false}, &moved)
	if moved.Hardware || moved.Category != nil {
		t.Errorf("the board after moving to software: %+v", moved)
	}
}
