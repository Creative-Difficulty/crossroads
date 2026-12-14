package api_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/scherepi/crossroads-backend/db"
)

// withChannels sets e up as the real site: Tickets, Please DMs people
// themselves, and adds them to channels.
func (e *env) withChannels(t *testing.T) *fakeSlack {
	t.Helper()
	slack := e.withSlack(t)
	e.api.DMRedirect = ""
	e.api.JoinChannel = "CXR"
	e.api.MemberChannels = []string{"CSTATION", "CHELP"}
	return slack
}

func (e *env) invites(t *testing.T, channel string) map[string]db.SlackChannelInvite {
	t.Helper()
	rows, err := e.queries.ListSlackChannelInvites(context.Background(), channel)
	if err != nil {
		t.Fatal(err)
	}
	byPerson := map[string]db.SlackChannelInvite{}
	for _, row := range rows {
		byPerson[row.SlackID] = row
	}
	return byPerson
}

func invitedUsers(calls []slackCall, channel string) []string {
	var users []string
	for _, c := range calls {
		if c.Body["channel"] == channel {
			users = append(users, strings.Split(c.Body["users"].(string), ",")...)
		}
	}
	slices.Sort(users)
	return users
}

func TestWelcomeDMsAndAddsToChannels(t *testing.T) {
	e := newEnv(t)
	slack := e.withChannels(t)
	ctx := context.Background()
	slack.members["CXR"] = []string{"UOLD"}
	slack.members["CHELP"] = []string{"UOLD"}

	user := e.newUser(t, "U1")
	if err := e.api.Welcome(ctx, *user); err != nil {
		t.Fatal(err)
	}
	if err := e.sendDMs(t); err != nil {
		t.Fatal(err)
	}
	posts := slack.called("chat.postMessage")
	if len(posts) != 1 || posts[0].Body["channel"] != "U1" || posts[0].Body["username"] != "Tickets, Please" {
		t.Fatalf("posts: %+v", posts)
	}
	text := posts[0].Body["text"].(string)
	if !strings.HasPrefix(text, "Hello <@U1>, Welcome aboard!") || !strings.Contains(text, "<#C0CD7F4RBK9>") ||
		!strings.HasSuffix(text, "<https://crossroads.test|crossroads.test>") {
		t.Errorf("welcome: %q", text)
	}
	if dms, _ := e.queries.ListWelcomeDMs(ctx, user.ID); len(dms) != 1 || dms[0].SentAt == nil || dms[0].ProjectID != nil {
		t.Errorf("welcome DMs: %+v", dms)
	}

	if err := e.api.SyncSlackChannels(ctx); err != nil {
		t.Fatal(err)
	}
	invites := slack.called("conversations.invite")
	if got := invitedUsers(invites, "CXR"); !slices.Equal(got, []string{"U1"}) {
		t.Errorf("invited to #crossroads: %v", got)
	}
	// Everyone in #crossroads, the new person and the old hand, goes to
	// station. UOLD was in help already, so only U1 is invited there.
	if got := invitedUsers(invites, "CSTATION"); !slices.Equal(got, []string{"U1", "UOLD"}) {
		t.Errorf("invited to station: %v", got)
	}
	if got := invitedUsers(invites, "CHELP"); !slices.Equal(got, []string{"U1"}) {
		t.Errorf("invited to help: %v", got)
	}
	for _, channel := range []string{"CXR", "CSTATION", "CHELP"} {
		for who, row := range e.invites(t, channel) {
			if row.InvitedAt == nil {
				t.Errorf("%s in %s: not marked invited: %+v", who, channel, row)
			}
		}
	}
	if help := e.invites(t, "CHELP"); help["UOLD"].Attempts != 0 {
		t.Errorf("UOLD was already in help, but counted as tried: %+v", help["UOLD"])
	}

	// Leaving a channel is for good: they aren't put back.
	slack.members["CHELP"] = []string{"UOLD"}
	before := len(slack.called("conversations.invite"))
	if err := e.api.SyncSlackChannels(ctx); err != nil {
		t.Fatal(err)
	}
	if after := len(slack.called("conversations.invite")); after != before {
		t.Errorf("invited %d more times after nobody new joined", after-before)
	}
}

func TestWelcomeSkipsWhoSlackWontAdd(t *testing.T) {
	e := newEnv(t)
	slack := e.withChannels(t)
	ctx := context.Background()
	slack.members["CXR"] = []string{"UA", "UGUEST", "UB"}
	slack.cantInvite["UGUEST"] = "user_is_restricted"

	if err := e.api.SyncSlackChannels(ctx); err != nil {
		t.Fatal(err)
	}
	if got := slack.members["CSTATION"]; !slices.Contains(got, "UA") || !slices.Contains(got, "UB") || slices.Contains(got, "UGUEST") {
		t.Errorf("station: %v", got)
	}
	guest := e.invites(t, "CSTATION")["UGUEST"]
	if guest.AbandonedAt == nil || !strings.Contains(*guest.Error, "user_is_restricted") {
		t.Errorf("guest: %+v", guest)
	}
}

func TestWelcomeWaitsWhenTheAppCantInvite(t *testing.T) {
	e := newEnv(t)
	slack := e.withChannels(t)
	ctx := context.Background()
	slack.members["CXR"] = []string{"UA"}
	slack.setFail("conversations.invite", "not_in_channel")

	if err := e.api.SyncSlackChannels(ctx); err == nil || !strings.Contains(err.Error(), "not_in_channel") {
		t.Fatalf("sync: %v", err)
	}
	row := e.invites(t, "CSTATION")["UA"]
	if row.Attempts != 0 || row.InvitedAt != nil || row.AbandonedAt != nil {
		t.Errorf("an invite the channel blocked counted against UA: %+v", row)
	}

	slack.setFail("conversations.invite", "")
	if err := e.api.SyncSlackChannels(ctx); err != nil {
		t.Fatal(err)
	}
	if row := e.invites(t, "CSTATION")["UA"]; row.InvitedAt == nil {
		t.Errorf("UA not invited once the app could: %+v", row)
	}
}

func TestWelcomeFromATestBuild(t *testing.T) {
	e := newEnv(t)
	slack := e.withSlack(t)
	e.api.DMRedirect = "CTEST"
	ctx := context.Background()
	slack.members["CXR"] = []string{"UA"}

	user := e.newUser(t, "U1")
	if err := e.api.Welcome(ctx, *user); err != nil {
		t.Fatal(err)
	}
	if err := e.sendDMs(t); err != nil {
		t.Fatal(err)
	}
	posts := slack.called("chat.postMessage")
	if len(posts) != 1 || posts[0].Body["channel"] != "CTEST" {
		t.Fatalf("posts: %+v", posts)
	}
	// Named, not mentioned, so the test channel doesn't ping them.
	if text := posts[0].Body["text"].(string); strings.Contains(text, "<@U1>") || !strings.Contains(text, "Hello Test,") {
		t.Errorf("welcome: %q", text)
	}
	if err := e.api.SyncSlackChannels(ctx); err != nil {
		t.Fatal(err)
	}
	if len(slack.called("conversations.invite")) != 0 || len(slack.called("conversations.members")) != 0 || len(e.invites(t, "CXR")) != 0 {
		t.Error("a test build added people to channels")
	}
}

func TestNoWelcomeWithoutSlack(t *testing.T) {
	e := newEnv(t)
	e.withChannels(t)
	user := e.newUser(t, "")
	if err := e.api.Welcome(context.Background(), *user); err != nil {
		t.Fatal(err)
	}
	if dms, _ := e.queries.ListWelcomeDMs(context.Background(), user.ID); len(dms) != 0 {
		t.Errorf("welcomed someone without Slack: %+v", dms)
	}
}
