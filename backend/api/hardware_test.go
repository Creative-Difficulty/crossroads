package api_test

import (
	"context"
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

// Hack Club's global fraud team doesn't take hardware, so hardware ships at
// the fraud check wait in a queue of their own, for reviewers an admin picks,
// and never go to Robert.
func TestHardwareFraudQueue(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	fake := e.withRobert(t)
	first := e.newStageReviewer(t, "UFIRST", true, false, false)
	fraud := e.newStageReviewer(t, "UFRAUD", false, true, false)
	hwFraud := e.newStageReviewer(t, "UHWFRAUD", false, false, false)
	if _, err := e.pool.Exec(context.Background(), "update users set can_hardware_fraud_review = true where id = $1", hwFraud.ID); err != nil {
		t.Fatal(err)
	}
	hwFraud.CanHardwareFraudReview = true

	maker := e.newUser(t, "UMAKER")
	body := hardwareNamed("lamp", "ht-lamp")
	p := e.createProject(t, maker, body)
	board := e.submitHours(t, maker, "UMAKER", p, "ht-lamp", 3600)

	// Robert being on doesn't send it to the fraud check; a reviewer does.
	if status, result := e.decide(t, first, board, map[string]any{"action": "approve"}); status != http.StatusOK || result.Submission.Status != "awaiting_hq" {
		t.Fatalf("approving with Robert on: %d %q, status %s, want awaiting_hq", status, result.Error, result.Submission.Status)
	}
	other := e.newUser(t, "UMAKER2")
	p2 := e.createProject(t, other, hardwareNamed("stand", "ht-stand"))
	id := e.submitHours(t, other, "UMAKER2", p2, "ht-stand", 3600)
	if status, result := e.decide(t, first, id, map[string]any{"action": "approve", "send_to_fraud": true}); status != http.StatusOK || result.Submission.Status != "fraud_check" {
		t.Fatalf("sending to the fraud check: %d %q, status %s", status, result.Error, result.Submission.Status)
	}
	if reasons := e.detail(t, hwFraud, id).Submission.FraudReasons; slices.Contains(reasons, "robert") {
		t.Errorf("fraud reasons %v: a hardware ship shouldn't go to Robert", reasons)
	}
	e.syncRobert(t)
	if len(fake.submitted) != 0 {
		t.Errorf("sent Robert %d projects, want none", len(fake.submitted))
	}

	var q struct {
		Counts map[string]int `json:"counts"`
		Items  []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	e.mustCall(t, hwFraud, http.StatusOK, "GET", "/api/review/queue?stage=hardware_fraud", nil, &q)
	if len(q.Items) != 1 || q.Items[0].ID != id || q.Counts["hardware_fraud"] != 1 || q.Counts["fraud"] != 0 {
		t.Errorf("the hardware fraud queue: %+v", q)
	}
	e.mustCall(t, fraud, http.StatusOK, "GET", "/api/review/queue?stage=fraud", nil, &q)
	if len(q.Items) != 0 {
		t.Errorf("the software fraud queue has %+v", q.Items)
	}

	// The software fraud check can't decide it; the hardware one can.
	if d := e.detail(t, fraud, id); d.CanDecide {
		t.Error("a software fraud reviewer can decide a hardware ship")
	}
	e.mustCall(t, fraud, http.StatusForbidden, "POST", "/api/review/next", map[string]any{"stage": "hardware_fraud"}, nil)
	if status, _ := e.decide(t, fraud, id, map[string]any{"action": "approve"}); status != http.StatusForbidden {
		t.Errorf("a software fraud reviewer passing it: got %d, want 403", status)
	}
	e.mustCall(t, hwFraud, http.StatusForbidden, "POST", "/api/review/next", map[string]any{"stage": "fraud"}, nil)
	var next struct {
		SubmissionID int64 `json:"submission_id"`
	}
	e.mustCall(t, hwFraud, http.StatusOK, "POST", "/api/review/next", map[string]any{"stage": "hardware_fraud"}, &next)
	if next.SubmissionID != id {
		t.Errorf("Next in hardware fraud: got %d, want %d", next.SubmissionID, id)
	}
	if status, result := e.decide(t, hwFraud, id, map[string]any{"action": "approve"}); status != http.StatusOK || result.Submission.Status != "awaiting_hq" {
		t.Errorf("passing it: %d %q, status %s", status, result.Error, result.Submission.Status)
	}
}

// A hardware ship's review page reads its repo: design files by kind, the
// FART's link, and checks them without flagging anything.
func TestHardwareRepoEvidence(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	reviewer := e.newReviewer(t)
	maker := e.newUser(t, "UMAKER")
	p := e.createProject(t, maker, hardwareNamed("lamp-pcb", "ht-lamp"))
	id := e.submitHours(t, maker, "UMAKER", p, "ht-lamp", 3600)

	var detail struct {
		Checks []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Fraud  bool   `json:"fraud"`
		} `json:"checks"`
		Hardware *struct {
			Files struct {
				PCB     []string `json:"pcb"`
				Gerbers []string `json:"gerbers"`
				CAD     []string `json:"cad"`
			} `json:"files"`
			ReadmeImages bool   `json:"readme_images"`
			FartURL      string `json:"fart_url"`
		} `json:"hardware"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(id), nil, &detail)
	hw := detail.Hardware
	if hw == nil {
		t.Fatal("no hardware evidence")
	}
	if len(hw.Files.PCB) != 3 || !slices.Equal(hw.Files.Gerbers, []string{"production/gerbers.zip"}) || !slices.Equal(hw.Files.CAD, []string{"case/case.f3d"}) {
		t.Errorf("files: %+v", hw.Files)
	}
	if !hw.ReadmeImages || hw.FartURL != "https://fart.hackclub.com/dev-example/lamp-pcb" {
		t.Errorf("images %v, FART %q", hw.ReadmeImages, hw.FartURL)
	}
	got := map[string]string{}
	for _, c := range detail.Checks {
		if strings.HasPrefix(c.ID, "hw_") {
			got[c.ID] = c.Status
			if c.Fraud {
				t.Errorf("%s is a fraud check", c.ID)
			}
		}
	}
	for _, id := range []string{"hw_design_files", "hw_pcb_source", "hw_gerbers", "hw_cad_source", "hw_readme_images"} {
		if got[id] != "pass" {
			t.Errorf("%s: %q, want pass (all: %v)", id, got[id], got)
		}
	}

	// A software ship has none of it.
	_, software := e.shipFor(t, "USOFT", 1)
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(software), nil, &detail)
	if detail.Hardware != nil {
		t.Errorf("a software ship has hardware evidence: %+v", detail.Hardware)
	}
}
