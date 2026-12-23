// Package projectkind is a project's kind (software, or hardware by how it
// tracks its time) and its ships'. It's the only code that writes the kind
// (Create, Save); the database holds the same rules. planning/INTERNALS.md, "Project kinds", explains it in full.
package projectkind

import (
	"context"
	"slices"
	"time"

	"github.com/scherepi/crossroads-backend/db"
)

// Kind is what a project is.
type Kind string

const (
	Software          Kind = "software"
	HardwareJournal   Kind = "crossroads"
	HardwareJournalMd Kind = "journal_md"
	HardwareHackatime Kind = "hackatime"
	HardwareUnchosen  Kind = ""
)

// Of is project's kind.
func Of(project db.Project) Kind {
	if !project.Hardware {
		return Software
	}
	return Kind(deref(project.JournalMode))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Hardware says whether it's reviewed in the hardware queue.
func (k Kind) Hardware() bool { return k != Software }

// KeepsJournal says whether its journal entries are written, changed, shipped
// and counted. On any other kind they're kept read-only.
func (k Kind) KeepsJournal() bool { return k == HardwareJournal }

// Hackatime says whether its time comes from Hackatime (software, or Lapse /
// Hackatime), so its Hackatime links count and more can be linked. On any
// other kind they stay, locked to it, and count for nothing.
func (k Kind) Hackatime() bool { return k == Software || k == HardwareHackatime }

// Makes says whether a project of kind k claims its time the way ship s
// did, so s can go back in review or have time added to it.
func (k Kind) Makes(s Ship) bool {
	switch s {
	case JournalShip:
		return k == HardwareJournal
	case JournalMdShip:
		return k == HardwareJournalMd
	default:
		return k.Hackatime()
	}
}

// Label is software or hardware, as makers see it.
func (k Kind) Label() string {
	if k.Hardware() {
		return "hardware"
	}
	return "software"
}

// Ship is what a ship claimed its time from, fixed when it was made. Anything
// about a ship asks this, not its project's kind, which a reviewer's move can
// have changed since.
type Ship int

const (
	HackatimeShip Ship = iota
	JournalShip
	JournalMdShip
)

// OfShip is what s claimed its time from.
func OfShip(s db.Submission) Ship {
	switch {
	case s.JournalCommit != nil:
		return JournalMdShip
	case s.Journal:
		return JournalShip
	default:
		return HackatimeShip
	}
}

// ModeFixed says why project's journal mode can't change anymore, as the
// end of "That's fixed now, since …", or "" if its maker can still switch
// it. The database sets journal_mode_fixed_at when the project is committed
// to it.
func ModeFixed(project db.Project) string {
	if project.JournalModeFixedAt == nil {
		return ""
	}
	return map[Kind]string{HardwareJournal: "you've written a journal entry", HardwareHackatime: "you've linked a Hackatime project", HardwareJournalMd: "you've shipped it"}[Kind(deref(project.JournalMode))]
}

// LegacyHackatime says whether project is hardware from before journals whose
// Hackatime time from then counts once on its next JOURNAL.md ship: it's in
// JOURNAL.md mode (or its maker hasn't picked yet, and can pick that), has
// Hackatime projects linked, and no JOURNAL.md ship of it has been approved.
// Not one a reviewer moved to hardware since: its maker was told its
// Hackatime time can't be shipped. INTERNALS.md, "Hackatime from before
// journals", says what then.
func LegacyHackatime(project db.Project, linked bool, submissions []db.Submission) bool {
	k := Of(project)
	return (k == HardwareJournalMd || k == HardwareUnchosen) && project.JournalsLiveAt != nil && project.MovedByReviewerAt == nil && linked && !slices.ContainsFunc(submissions, func(s db.Submission) bool {
		return s.Status == db.SubmissionStatusApproved && OfShip(s) == JournalMdShip
	})
}

// TypeFixed says whether a project's type (software or hardware) and its
// category are fixed for everyone, reviewers too: once a ship has been
// approved by a reviewer (and wasn't rejected after), or the project was
// hard-rejected.
func TypeFixed(project db.Project, submissions []db.Submission) bool {
	if HardRejected(project, submissions) {
		return true
	}
	return slices.ContainsFunc(submissions, func(s db.Submission) bool {
		return s.Status != db.SubmissionStatusRejected && s.ApprovedSeconds != nil
	})
}

// HardRejected says whether project was hard-rejected: it can't be shipped
// again, and nothing about it changes.
func HardRejected(project db.Project, submissions []db.Submission) bool {
	return len(submissions) > 0 && project.ResubmitBlockedAt != nil
}

// MakerLocked says why project's maker can't move it between software and
// hardware anymore, or "" if they can.
func MakerLocked(project db.Project, submissions []db.Submission, linked, journaled bool) string {
	k := Of(project)
	var why string
	switch {
	case HardRejected(project, submissions):
		return "It was rejected and can't be shipped again, so it stays " + k.Label() + " and its category can't change."
	case TypeFixed(project, submissions):
		return "It already has an approved ship, so it stays " + k.Label() + " and its category can't change."
	case project.MovedByReviewerAt != nil:
		why = "A reviewer moved it to " + k.Label()
	case k == HardwareJournalMd:
		why = "It's in JOURNAL.md mode"
	case journaled:
		why = "It has journal entries"
	case linked:
		why = "It has Hackatime projects linked"
	default:
		return ""
	}
	other := map[bool]string{true: "software", false: "hardware"}[k.Hardware()]
	return why + ", so only a reviewer can move it to " + other + "."
}

// Want is the kind a request asks for, with hardware and mode as sent (nil
// if left out); byReviewer says a reviewer is moving it. A chosen journal mode is kept unless another is
// sent and it isn't fixed. A project going to hardware without one gets the
// one sent: a maker who sent none keeps their journal on Crossroads, and a
// reviewer's move leaves it to the maker to pick (HardwareUnchosen) until
// they send one. If it can't be, status and problem say why.
func Want(current db.Project, hardware *bool, mode *string, byReviewer bool) (to Kind, status int, problem string) {
	k := Of(current)
	toHardware := k.Hardware()
	if hardware != nil {
		toHardware = *hardware
	}
	if !toHardware {
		if mode != nil {
			return k, 422, "Only hardware projects pick how they track their time: a software project's comes from Hackatime."
		}
		return Software, 0, ""
	}
	if mode != nil && !slices.Contains([]Kind{HardwareJournal, HardwareJournalMd, HardwareHackatime}, Kind(*mode)) {
		return k, 422, "Pick how this project tracks its time: crossroads, journal_md or hackatime."
	}
	chosen, fixed := Kind(deref(current.JournalMode)), ModeFixed(current)
	switch {
	case mode != nil && Kind(*mode) != chosen && fixed != "":
		where := map[Kind]string{HardwareJournal: "your journal on Crossroads", HardwareJournalMd: "your JOURNAL.md", HardwareHackatime: "Lapse / Hackatime"}[chosen]
		return k, 409, "This project's time comes from " + where + ". That's fixed now, since " + fixed + ". Start a new project to track time another way."
	case mode != nil:
		return Kind(*mode), 0, ""
	case chosen != "":
		return chosen, 0, ""
	// One still waiting for its maker to pick stays so until they send one.
	case byReviewer || k == HardwareUnchosen:
		return HardwareUnchosen, 0, ""
	default:
		return HardwareJournal, 0, ""
	}
}

// Create makes a project of kind k. params' kind columns are set from k: a
// software project hasn't chosen its journal mode yet.
func Create(ctx context.Context, q *db.Queries, params db.CreateProjectParams, k Kind) (db.Project, error) {
	params.Hardware = k.Hardware()
	if k != Software && k != HardwareUnchosen {
		params.JournalMode = new(string(k))
	}
	return q.CreateProject(ctx, params)
}

// Save writes project, with its other fields changed by the caller, as kind
// to. before is the project as it was, locked by the caller, who has checked
// the switch is allowed; byReviewer says a reviewer is moving it.
func Save(ctx context.Context, q *db.Queries, before, project db.Project, to Kind, byReviewer bool) (db.Project, error) {
	project.Hardware = to.Hardware()
	project.JournalMode = before.JournalMode // software keeps the mode it chose
	if to != Software && to != HardwareUnchosen {
		project.JournalMode = new(string(to))
	}
	if byReviewer && to.Hardware() != Of(before).Hardware() {
		project.MovedByReviewerAt = new(time.Now())
	}
	return q.UpdateProject(ctx, db.UpdateProjectParams{
		ID: project.ID, UserID: project.UserID, Name: project.Name, Description: project.Description,
		RepoUrl: project.RepoUrl, DemoUrl: project.DemoUrl, ScreenshotUrl: project.ScreenshotUrl,
		Category: project.Category, Hardware: project.Hardware, JournalMode: project.JournalMode,
		MovedByReviewerAt: project.MovedByReviewerAt,
	})
}
