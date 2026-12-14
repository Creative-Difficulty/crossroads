package api

// Welcoming people on Slack. Someone new to Crossroads gets a DM from Tickets,
// Please (sent with the DMs about projects, dms.go) and is added to
// #crossroads. Everyone in #crossroads, however they got there, is added to
// #crossroads-station and #crossroads-help.
//
// Each person is added to each channel once, ever (slack_channel_invites), so
// someone who leaves a channel stays out of it. The first pass adds everyone
// already in #crossroads.
//
// Only the real site adds anyone (JoinChannel is empty everywhere else), and
// its welcome DMs go to DMRedirect like the rest. The bot has to be in every
// one of these channels, with the channels:write.invites scope.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/slack"
)

// The channels the welcome talks about.
const (
	CrossroadsChannel = "C0CDHHFABAR" // #crossroads
	HelpChannel       = "C0CD7F4RBK9" // #crossroads-help
	StationChannel    = "C0CGSJP0L05" // #crossroads-station
)

const (
	// People invited in one call. If Slack won't add one of them, they're
	// tried one at a time.
	inviteBatch = 100
	// Tries before giving up on inviting someone, for errors that aren't
	// about the whole channel.
	inviteTries = 5
)

// Slack errors about inviting one person that trying again won't fix.
var inviteUndeliverable = map[string]bool{
	"user_not_found":           true,
	"user_is_restricted":       true, // a guest
	"user_is_ultra_restricted": true,
	"user_is_bot":              true,
	"cant_invite_self":         true, // the app itself
	"cant_invite":              true,
	"ura_max_channels":         true,
	"user_disabled":            true,
	"account_inactive":         true,
	"invalid_user":             true,
}

// Slack errors about the channel or the app, not the people: nobody can be
// invited until someone fixes it, so nobody is tried one at a time or
// counted as tried.
var inviteBlocked = map[string]bool{
	"not_in_channel":    true, // the app isn't in it
	"channel_not_found": true,
	"is_archived":       true,
	"missing_scope":     true,
	"not_authed":        true,
	"invalid_auth":      true,
	"restricted_action": true, // the workspace doesn't let the app invite
	"ratelimited":       true,
}

// Welcome welcomes someone who just signed in for the first time. Without a
// Slack ID there's no one on Slack to welcome.
func (a *API) Welcome(ctx context.Context, user db.User) error {
	if user.SlackID == nil {
		return nil
	}
	_, err := a.Queries.AddWelcomeDM(ctx, db.AddWelcomeDMParams{UserID: user.ID, Text: a.welcomeDM(user)})
	if err != nil || a.JoinChannel == "" {
		return err
	}
	return a.Queries.AddSlackChannelInvite(ctx, db.AddSlackChannelInviteParams{SlackID: *user.SlackID, ChannelID: a.JoinChannel})
}

// welcomeDM greets user by mention, or by name where it goes to DMRedirect,
// so a test build doesn't ping them.
func (a *API) welcomeDM(user db.User) string {
	who := "<@" + *user.SlackID + ">"
	if a.DMRedirect != "" {
		who = slackEscape(user.Name)
	}
	site := strings.TrimSuffix(a.PublicURL, "/")
	return fmt.Sprintf(`Hello %s, Welcome aboard! :wavey:
Crossroads is a event running in February 2027 where a group of 30 teens build projects for 65 hours, then travel by train across Europe together. Everything (including train passes, food and accommodation) is totally free for teenagers who qualify by building projects. Can’t come? We’re also providing funding and prizes for every teen who ships a technical project.

:cr-logo: Go say hello in <#%s>, if you have a project idea you should share it there!
:cr-logo: If you have any questions, ask in <#%s>
:cr-logo: Keep an eye on <#%s>, that’s where important announcements are sent!

Start your project at <%s|%s>`,
		who, CrossroadsChannel, HelpChannel, StationChannel, site, strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://"))
}

// RunSlackChannels adds people to the channels every interval until ctx is
// done.
func (a *API) RunSlackChannels(ctx context.Context, interval time.Duration) {
	for {
		if err := a.SyncSlackChannels(ctx); err != nil {
			log.Printf("adding people to Slack channels: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// SyncSlackChannels adds people new to Crossroads to JoinChannel, then
// everyone in it to each of MemberChannels.
func (a *API) SyncSlackChannels(ctx context.Context) error {
	if a.Slack == nil || a.JoinChannel == "" {
		return nil
	}
	// New people first, so they're among the members read next.
	errs := []error{a.sendSlackInvites(ctx, a.JoinChannel)}
	members, err := a.Slack.Members(ctx, a.JoinChannel)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, channel := range a.MemberChannels {
		err := a.Queries.AddSlackChannelInvites(ctx, db.AddSlackChannelInvitesParams{SlackIds: members, ChannelID: channel})
		if err == nil {
			err = a.sendSlackInvites(ctx, channel)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// sendSlackInvites invites the people due an invite to channel. Anyone
// already in it is marked done without one.
func (a *API) sendSlackInvites(ctx context.Context, channel string) error {
	rows, err := a.Queries.ListSlackChannelInvitesToSend(ctx, channel)
	if err != nil || len(rows) == 0 {
		return err
	}
	members, err := a.Slack.Members(ctx, channel)
	if err != nil {
		return fmt.Errorf("reading %s: %w", channel, err)
	}
	var there []int64
	rows = slices.DeleteFunc(rows, func(row db.SlackChannelInvite) bool {
		if slices.Contains(members, row.SlackID) {
			there = append(there, row.ID)
			return true
		}
		return false
	})
	if err := a.markInvited(ctx, there, 0); err != nil {
		return err
	}

	for batch := range slices.Chunk(rows, inviteBatch) {
		users := make([]string, len(batch))
		ids := make([]int64, len(batch))
		for i, row := range batch {
			users[i], ids[i] = row.SlackID, row.ID
		}
		err := a.Slack.Invite(ctx, channel, users)
		switch code := slackCode(err); {
		case err == nil:
			if err := a.markInvited(ctx, ids, 1); err != nil {
				return err
			}
			continue
		case code == "" || inviteBlocked[code]:
			// Not about anyone in particular, so it's nobody's try.
			return fmt.Errorf("inviting to %s: %w", channel, err)
		}
		// Someone in the batch can't be added. One at a time, the rest can.
		for _, row := range batch {
			if err := a.inviteOne(ctx, channel, row); err != nil {
				return err
			}
		}
	}
	return nil
}

// inviteOne invites one person and records how it went. It returns an error
// only when the rest should wait: the channel can't take anyone, Slack wants
// a break or can't be reached, or the database failed.
func (a *API) inviteOne(ctx context.Context, channel string, row db.SlackChannelInvite) error {
	err := a.Slack.Invite(ctx, channel, []string{row.SlackID})
	code := slackCode(err)
	switch {
	case err == nil, code == "already_in_channel":
		return a.markInvited(ctx, []int64{row.ID}, 1)
	case code == "" || inviteBlocked[code]:
		return fmt.Errorf("inviting to %s: %w", channel, err)
	case inviteUndeliverable[code] || row.Attempts+1 >= inviteTries:
		return a.Queries.AbandonSlackChannelInvite(ctx, db.AbandonSlackChannelInviteParams{ID: row.ID, Error: new(err.Error())})
	}
	// Something that may pass: try them again later.
	log.Printf("inviting %s to %s: %v", row.SlackID, channel, err)
	return a.Queries.RetrySlackChannelInvite(ctx, db.RetrySlackChannelInviteParams{
		ID: row.ID, Error: new(err.Error()), NextTryAt: time.Now().Add(min(time.Minute<<min(row.Attempts, 6), dmMaxWait)),
	})
}

func (a *API) markInvited(ctx context.Context, ids []int64, tried int32) error {
	if len(ids) == 0 {
		return nil
	}
	return a.Queries.MarkSlackChannelInvited(ctx, db.MarkSlackChannelInvitedParams{Ids: ids, Tried: tried})
}

// slackCode is Slack's error code for err, or "" if it isn't Slack turning a
// call down.
func slackCode(err error) string {
	var slackErr *slack.Error
	if errors.As(err, &slackErr) {
		return slackErr.Code
	}
	return ""
}
