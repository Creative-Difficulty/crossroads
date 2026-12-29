package api_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/scherepi/crossroads-backend/db"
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
	p := e.newHardware(t, user, "cad-stand", false)
	path := "/api/projects/" + itoa(p)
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
	e.shipJournal(t, user, p, 3600)
	e.mustCall(t, user, http.StatusOK, "GET", path, nil, &got)
	if !got.Hardware || got.Category == nil || *got.Category != "cad" {
		t.Errorf("after shipping a CAD-only repo: %+v", got)
	}

	// A board with firmware isn't.
	board := e.newHardware(t, user, "pcb-board", false)
	e.shipJournal(t, user, board, 3600)
	e.mustCall(t, user, http.StatusOK, "GET", "/api/projects/"+itoa(board), nil, &got)
	if !got.Hardware || got.Category != nil {
		t.Errorf("after shipping a board: %+v", got)
	}

	// Switching either way clears the category.
	body := projectNamed("racer")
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
		p := e.newHardware(t, user, repo, false)
		return e.shipJournal(t, user, p, 3600), p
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

	// A reviewer moves a project that's the wrong kind, and its ship waiting
	// for review moves with it; its maker is told. Moving it clears its
	// category; its Hackatime projects stay linked, unused while it's hardware.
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
		if ev.Kind == "note" && ev.Message != nil {
			notes = append(notes, *ev.Message)
		}
	}
	if want := []string{
		"A reviewer moved this project and this ship from software to hardware. Ship #1 is still reviewed on its time from Hackatime (ht-U1).",
		"A reviewer moved this project and this ship from hardware to software. Ship #1 is still reviewed on its time from Hackatime (ht-U1).",
	}; !slices.Equal(notes, want) {
		t.Errorf("notes to the maker: %q", notes)
	}

	// A board moved to software needs a category, or it couldn't ship.
	var refused apiError
	if status := e.call(t, ana, "PATCH", "/api/review/projects/"+itoa(boardProject), map[string]any{"hardware": false}, &refused); status != http.StatusUnprocessableEntity || !strings.Contains(refused.Error, "Pick a category") {
		t.Errorf("moving the board to software without a category: %d %q", status, refused.Error)
	}
	e.mustCall(t, ana, http.StatusOK, "PATCH", "/api/review/projects/"+itoa(boardProject), map[string]any{"hardware": false, "category": "other"}, &moved)
	if moved.Hardware || moved.Category == nil || *moved.Category != "other" {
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

// First reviews of software and hardware are separate permissions: each
// reviewer decides only their own kind, and is never handed the other.
func TestSoftwareAndHardwareReviewers(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	setKinds := func(u *db.User, software, hardware bool) {
		t.Helper()
		if _, err := e.pool.Exec(context.Background(), "update users set can_review = $2, can_hardware_review = $3 where id = $1", u.ID, software, hardware); err != nil {
			t.Fatal(err)
		}
		u.CanReview, u.CanHardwareReview = software, hardware
	}
	sw, hw := e.newStageReviewer(t, "USW", false, false, false), e.newStageReviewer(t, "UHW", false, false, false)
	setKinds(sw, true, false)
	setKinds(hw, false, true)
	hq := e.newStageReviewer(t, "UHQ", false, false, true)

	maker, other := e.newUser(t, "UMAKER"), e.newUser(t, "UMAKER2")
	game := e.createProject(t, maker, projectNamed("game", "ht-game"))
	board := e.createProject(t, other, hardwareNamed("board", "ht-board"))
	gameShip := e.submitHours(t, maker, "UMAKER", game, "ht-game", 3600)
	boardShip := e.submitHours(t, other, "UMAKER2", board, "ht-board", 3600)

	// next is the ship Next gives, or 0 for none.
	next := func(u *db.User, stage string) int64 {
		t.Helper()
		var got struct {
			SubmissionID int64 `json:"submission_id"`
		}
		if status := e.call(t, u, "POST", "/api/review/next", map[string]any{"stage": stage}, &got); status != http.StatusOK && status != http.StatusNoContent {
			t.Fatalf("Next in %s: got %d", stage, status)
		}
		return got.SubmissionID
	}
	for _, c := range []struct {
		who          *db.User
		mine, theirs int64
		stage, not   string
	}{{sw, gameShip, boardShip, "review", "hardware"}, {hw, boardShip, gameShip, "hardware", "review"}} {
		if e.detail(t, c.who, c.theirs).CanDecide || !e.detail(t, c.who, c.mine).CanDecide {
			t.Errorf("the %s reviewer can decide the wrong ships", c.stage)
		}
		e.mustCall(t, c.who, http.StatusForbidden, "POST", "/api/review/next", map[string]any{"stage": c.not}, nil)
		e.mustCall(t, c.who, http.StatusForbidden, "POST", "/api/review/submissions/"+itoa(c.theirs)+"/claim", nil, nil)
		if status, _ := e.decide(t, c.who, c.theirs, map[string]any{"action": "reject", "feedback": "No."}); status != http.StatusForbidden {
			t.Errorf("the %s reviewer deciding the other kind: got %d, want 403", c.stage, status)
		}
		if got := next(c.who, c.stage); got != c.mine {
			t.Errorf("Next in %s: got %d, want %d", c.stage, got, c.mine)
		}
	}

	// Moving a ship to the queue they don't review lets go of it, so whoever
	// does can take it.
	e.mustCall(t, sw, http.StatusOK, "PATCH", "/api/review/projects/"+itoa(game.ID), map[string]any{"hardware": true}, nil)
	e.mustCall(t, hw, http.StatusOK, "POST", "/api/review/submissions/"+itoa(gameShip)+"/claim", nil, nil)
	e.mustCall(t, hw, http.StatusOK, "PATCH", "/api/review/projects/"+itoa(game.ID), map[string]any{"hardware": false, "category": "game"}, nil)
	if got := next(sw, "review"); got != gameShip {
		t.Errorf("Next in review after it moved back: got %d, want %d", got, gameShip)
	}

	// A ship sent back to someone who no longer reviews its kind isn't handed
	// to them.
	if status, result := e.decide(t, sw, gameShip, map[string]any{"action": "approve"}); status != http.StatusOK {
		t.Fatalf("approving the game: %d %q", status, result.Error)
	}
	if status, result := e.decide(t, hq, gameShip, map[string]any{"action": "send_back", "internal_notes": "Look again."}); status != http.StatusOK {
		t.Fatalf("sending it back: %d %q", status, result.Error)
	}
	setKinds(sw, false, true)
	if got := next(sw, "hardware"); got != 0 {
		t.Errorf("Next in hardware with a software ship sent back to them: got %d, want nothing", got)
	}
}
