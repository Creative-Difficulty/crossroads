package api_test

import (
	"context"
	"net/http"
	"testing"
)

type hardwareBankResponse struct {
	Bank *struct {
		Queue    int64   `json:"queue"`
		Unlocked bool    `json:"unlocked"`
		Reviews  int64   `json:"reviews"`
		Tickets  float64 `json:"tickets"`
		Payout   int32   `json:"payout"`
		Claimed  *struct {
			Tickets int32 `json:"tickets"`
		} `json:"claimed"`
	} `json:"bank"`
}

// Each hardware review puts a ticket in the reviewer's bank, a soft reject
// half; software reviews don't. Under 5 in the hardware queue unlocks it,
// and a claim pays it once, rounded up, after the reviewer's trial.
func TestHardwareBank(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	if _, err := e.pool.Exec(context.Background(), `delete from hardware_banks;
		insert into hardware_banks (starts_at, ends_at) values (now() - interval '1 minute', now() + interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	ana := e.newStageReviewer(t, "UANA", true, false, false)
	bo := e.newStageReviewer(t, "UBO", true, false, false)
	e.passTrial(t, ana)

	shipHardware := func(slackID string) int64 {
		t.Helper()
		user := e.newUser(t, slackID)
		body := projectNamed("p-"+slackID, "ht-"+slackID)
		body["repo_url"] = "https://github.com/dev-example/pcb-" + slackID
		body["hardware"], body["journal_mode"] = true, "hackatime"
		delete(body, "category")
		p := e.createProject(t, user, body)
		return e.submitHours(t, user, slackID, p, "ht-"+slackID, 3600)
	}
	var ships []int64
	for _, id := range []string{"U1", "U2", "U3", "U4", "U5", "U6"} {
		ships = append(ships, shipHardware(id))
	}
	software, _ := e.shipCategorized(t, "U7", "game")

	bank := func(who string) hardwareBankResponse {
		t.Helper()
		user := ana
		if who == "bo" {
			user = bo
		}
		var got hardwareBankResponse
		e.mustCall(t, user, http.StatusOK, "GET", "/api/review/hardware-bank", nil, &got)
		if got.Bank == nil {
			t.Fatal("no bank")
		}
		return got
	}
	if b := bank("ana").Bank; b.Queue != 6 || b.Unlocked || b.Tickets != 0 {
		t.Fatalf("to start: %+v", b)
	}
	e.mustCall(t, ana, http.StatusConflict, "POST", "/api/review/hardware-bank/claim", nil, nil)

	decideOK := func(id int64, body map[string]any) {
		t.Helper()
		copied := map[string]any{}
		for k, v := range body {
			copied[k] = v
		}
		if status, result := e.decide(t, ana, id, copied); status != http.StatusOK {
			t.Fatalf("deciding %d: %d %q", id, status, result.Error)
		}
	}
	decideOK(software, map[string]any{"action": "approve"})
	decideOK(ships[0], map[string]any{"action": "approve"})
	if b := bank("ana").Bank; b.Queue != 5 || b.Unlocked || b.Reviews != 1 || b.Tickets != 1 {
		t.Fatalf("after one hardware approval and a software one: %+v", b)
	}
	// Switching the project to software afterwards doesn't take it back out
	// (past the rule that an approved project can't switch).
	if _, err := e.pool.Exec(context.Background(), `begin; set local session_replication_role = replica;
		update projects set hardware = false, category = 'other' where id = (select project_id from submissions where id = `+itoa(ships[0])+`); commit`); err != nil {
		t.Fatal(err)
	}
	if b := bank("ana").Bank; b.Reviews != 1 || b.Tickets != 1 {
		t.Fatalf("after the maker switched to software: %+v", b)
	}
	decideOK(ships[1], softReject)
	b := bank("ana").Bank
	if b.Queue != 4 || !b.Unlocked || b.Reviews != 2 || b.Tickets != 1.5 || b.Payout != 2 {
		t.Fatalf("after a soft reject took the queue to 4: %+v", b)
	}

	before := e.stamps(t, ana)
	var claimed hardwareBankResponse
	e.mustCall(t, ana, http.StatusOK, "POST", "/api/review/hardware-bank/claim", nil, &claimed)
	if claimed.Bank.Claimed == nil || claimed.Bank.Claimed.Tickets != 2 {
		t.Fatalf("the claim: %+v", claimed.Bank)
	}
	if got := e.stamps(t, ana) - before; got != 2 {
		t.Errorf("tickets from the claim: %d, want 2", got)
	}
	e.mustCall(t, ana, http.StatusConflict, "POST", "/api/review/hardware-bank/claim", nil, nil)

	// The queue filling up again doesn't lock it; bo's trial does stop theirs.
	shipHardware("U8")
	shipHardware("U9")
	if status, result := e.decide(t, bo, ships[2], map[string]any{"action": "approve"}); status != http.StatusOK {
		t.Fatalf("bo deciding: %d %q", status, result.Error)
	}
	if b := bank("bo").Bank; !b.Unlocked || b.Queue != 5 || b.Tickets != 1 || b.Claimed != nil {
		t.Fatalf("bo's bank: %+v", b)
	}
	e.mustCall(t, bo, http.StatusConflict, "POST", "/api/review/hardware-bank/claim", nil, nil)
}
