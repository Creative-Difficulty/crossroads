package main

import (
	"cmp"
	"context"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/scherepi/crossroads-backend/activity"
	"github.com/scherepi/crossroads-backend/airtable"
	"github.com/scherepi/crossroads-backend/airtablesync"
	"github.com/scherepi/crossroads-backend/api"
	"github.com/scherepi/crossroads-backend/audit"
	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/cachet"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/devgithub"
	"github.com/scherepi/crossroads-backend/devhackatime"
	"github.com/scherepi/crossroads-backend/devhcb"
	"github.com/scherepi/crossroads-backend/devlapse"
	"github.com/scherepi/crossroads-backend/github"
	"github.com/scherepi/crossroads-backend/hackatime"
	"github.com/scherepi/crossroads-backend/hca"
	"github.com/scherepi/crossroads-backend/hcb"
	"github.com/scherepi/crossroads-backend/lapse"
	"github.com/scherepi/crossroads-backend/linkcheck"
	"github.com/scherepi/crossroads-backend/respond"
	"github.com/scherepi/crossroads-backend/robert"
	"github.com/scherepi/crossroads-backend/slack"
	"github.com/scherepi/crossroads-backend/slackclicks"
	"github.com/scherepi/crossroads-backend/unified"
	"github.com/scherepi/crossroads-backend/uploads"
)

// Only Hackatime time from here on counts toward Crossroads. It was Oct 30,
// the day the RSVP page first went up, until Nov 19 moved it back to Aug 1.
var hoursStart = time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)

// The home page's community goal: 500 hours together by 11:59 PM Eastern on
// November 18 (EST, UTC-5). It was 200 hours by November 15 until Nov 11.
var communityGoal = api.CommunityGoal{
	Seconds: 500 * 3600,
	Ends:    time.Date(2026, time.November, 18, 23, 59, 0, 0, time.FixedZone("EST", -5*3600)),
}

// Superadmins are admins who can also read the audit log. It's exactly these
// Slack IDs, set at startup and every sign-in, and nothing in the app can
// change it: adding someone takes a commit here.
var superadmins = []string{
	"U083W5CCFDG", // Joaquin
	"U0A3V0EN3AQ", // Joaquin (guacreview)
	"U078ZJHUKFW", // Max
	"U08RVF1BAN4", // Barnav
	"U0BAAHY7AQK", // Max (alt)
}

// Superadmins on every build but the real site, dev and local, on top of
// those above. dev-db is a copy of the real database, so they see what's in it.
var devSuperadmins = []string{
	"U091S33V9JB", // Carlos
}

// superadminsFor is the superadmin list for the site at publicURL.
func superadminsFor(publicURL string) []string {
	if strings.TrimSuffix(publicURL, "/") == realSite {
		return superadmins
	}
	return slices.Concat(superadmins, devSuperadmins)
}

// Announcements from the admin page's Announce tab go to #crossroads-station
// from the real site, and to #xr-station-test (private) from every other
// build, dev and local, so trying them out never reaches the real channel.
// Tickets, Please's DMs about people's projects work the same way: only the
// real site sends them to the people they're for, and every other build
// sends them all to #xr-station-test, since dev-db is a copy of the real
// database.
const (
	realSite       = "https://crossroads.hackclub.com"
	stationChannel = api.StationChannel
	testChannel    = "C0CHU1G66AW" // #xr-station-test
	// Where Tickets, Please posts the top reviewers on Sundays and Wednesdays
	// from the real site (api/reviewleaders.go). Other builds post to
	// testChannel.
	reviewChannel = "C0CG1SF4FEH"
	// Where Tickets, Please tells the team a profile was reported, from the
	// real site (api/profilebox.go). Other builds post to testChannel.
	maintenanceChannel = "C0CQWH75BH9" // #railroad-maintenance
)

// The launch sale: from launch on November 6 until 11:59 PM Eastern on
// Sunday, December 6, to celebrate the community reaching its goal. It first
// ran for a week, to Nov 13, then until the goal closed on Nov 18, then two
// weeks past that, to Dec 2, then to Friday, Dec 4.
var saleEnd = time.Date(2026, time.December, 6, 23, 59, 0, 0, time.FixedZone("EST", -5*3600))

func main() {
	ctx := context.Background()

	// An empty URL would fall back to Postgres' defaults (localhost:5432), which
	// could be some other project's database.
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL has to be set")
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		log.Fatalf("connecting to postgres: %v", err)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		log.Fatalf("migrating: %v", err)
	}

	clientID, clientSecret, redirectURL := os.Getenv("HCA_CLIENT_ID"), os.Getenv("HCA_CLIENT_SECRET"), os.Getenv("HCA_REDIRECT_URL")
	if clientID == "" || clientSecret == "" || redirectURL == "" {
		log.Fatal("HCA_CLIENT_ID, HCA_CLIENT_SECRET and HCA_REDIRECT_URL have to be set")
	}
	// The site's public address, which defaults to the site the sign-in
	// redirect points at. It's how the real site knows it's the real one.
	publicURL := os.Getenv("PUBLIC_URL")
	if publicURL == "" {
		u, err := url.Parse(redirectURL)
		if err != nil || u.Host == "" {
			log.Fatal("HCA_REDIRECT_URL has to be a full URL, or set PUBLIC_URL")
		}
		publicURL = u.Scheme + "://" + u.Host
	}

	siteSuperadmins := superadminsFor(publicURL)
	if err := db.New(pool).SyncSuperadmins(ctx, siteSuperadmins); err != nil {
		log.Fatalf("setting superadmins: %v", err)
	}
	hcaClient := hca.New(hca.Config{ClientID: clientID, ClientSecret: clientSecret, RedirectURL: redirectURL})
	a := &auth.Auth{
		Queries:       db.New(pool),
		HCA:           hcaClient,
		SecureCookies: strings.HasPrefix(redirectURL, "https://"),
		Superadmins:   siteSuperadmins,
	}

	// DEV_MODE=1 adds a sign-in that skips Hack Club Auth and a fake Hackatime,
	// for trying the whole flow locally. Anyone could sign in as anyone, so it
	// refuses to run anywhere but a developer's machine.
	addr := ":" + cmp.Or(os.Getenv("PORT"), "8080")
	devMode := os.Getenv("DEV_MODE") == "1"
	hackatimeConfig := hackatime.Config{}
	if devMode {
		if !runsLocally(redirectURL) {
			log.Fatal("DEV_MODE only runs locally, outside Kubernetes and with an http://localhost HCA_REDIRECT_URL; it lets anyone sign in as anyone")
		}
		hackatimeConfig.BaseURL = "http://localhost" + addr + "/dev/hackatime"
		log.Print("DEV_MODE is on: /dev/login signs in without Hack Club Auth, and Hackatime is faked")
	}

	stampsPerHour, err := strconv.Atoi(os.Getenv("STAMPS_PER_HOUR"))
	if err != nil || stampsPerHour <= 0 {
		log.Fatal("STAMPS_PER_HOUR has to be set to a whole number above 0")
	}
	// Uploaded images go to the R2 bucket R2_BUCKET, public at R2_PUBLIC_URL,
	// with the AWS_* keys of its S3 API. Without one they're stored on disk and
	// served at /uploads/, with absolute URLs (project links have to be)
	// built from publicURL.
	uploadStore := &uploads.Store{
		Dir:     cmp.Or(os.Getenv("UPLOADS_DIR"), "data/uploads"),
		BaseURL: strings.TrimSuffix(publicURL, "/") + "/uploads/",
	}
	if bucket := os.Getenv("R2_BUCKET"); bucket != "" {
		publicURL, endpoint := os.Getenv("R2_PUBLIC_URL"), os.Getenv("AWS_ENDPOINT_URL_S3")
		if !strings.HasPrefix(publicURL, "https://") || endpoint == "" {
			log.Fatal("R2_BUCKET is set, so R2_PUBLIC_URL has to be its public https address, and AWS_ENDPOINT_URL_S3 its S3 API's")
		}
		// WhenRequired: the SDK's default sends the checksum after the body, in
		// a streaming format Cloudflare's docs say R2 doesn't support.
		uploadStore.Bucket = &uploads.Bucket{Name: bucket, PublicURL: publicURL, Client: s3.New(s3.Options{
			Region: "auto", BaseEndpoint: &endpoint, RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
			Credentials: credentials.NewStaticCredentialsProvider(os.Getenv("AWS_ACCESS_KEY_ID"), os.Getenv("AWS_SECRET_ACCESS_KEY"), ""),
		})}
	} else if !devMode {
		log.Print("R2_BUCKET isn't set, so uploaded images are stored on this server's disk, in UPLOADS_DIR")
	}

	// Sidekick is off in dev mode: dev data isn't for real reviewers.
	sidekickSecret := os.Getenv("SIDEKICK_SECRET")
	if devMode && sidekickSecret != "" {
		log.Print("DEV_MODE is on, so /api/sidekick is off even though SIDEKICK_SECRET is set")
		sidekickSecret = ""
	}
	// GitHub stats and link checks for reviewers. In dev mode GitHub is faked,
	// and so are links on the example projects' made-up hosts.
	githubConfig := github.Config{Token: os.Getenv("GITHUB_TOKEN"), ProxyKey: os.Getenv("GH_PROXY_API_KEY")}
	var links linkcheck.Checker = linkcheck.New()
	// Searching the Unified YSWS DB for projects another program paid for.
	// Read-only; dev mode never touches it.
	var unifiedLookup unified.Lookup
	if devMode {
		githubConfig = github.Config{BaseURL: "http://localhost" + addr + "/dev/github"}
		links = linkcheck.Dev{Real: links}
		unifiedLookup = unified.Dev{}
	} else if token := os.Getenv("UNIFIED_AIRTABLE_TOKEN"); token != "" {
		unifiedLookup = unified.NewAirtable(token)
	} else {
		log.Print("UNIFIED_AIRTABLE_TOKEN isn't set, so reviews don't check the Unified YSWS DB for double-dipping")
	}
	announceChannel, dmRedirect, reviewLeadersChannel, reportsChannel := testChannel, testChannel, testChannel, testChannel
	// Only the real site adds people to Slack channels (api/welcome.go), and
	// only with SLACK_WELCOME=1: the welcomes are still being worked on, so
	// they're off unless switched on, the welcome DM included.
	slackWelcome := os.Getenv("SLACK_WELCOME") == "1"
	var joinChannel string
	var memberChannels []string
	if strings.TrimSuffix(publicURL, "/") == realSite {
		announceChannel, dmRedirect, reviewLeadersChannel, reportsChannel = stationChannel, "", reviewChannel, maintenanceChannel
		if slackWelcome {
			joinChannel, memberChannels = api.CrossroadsChannel, []string{api.StationChannel, api.HelpChannel}
		}
	}
	if !slackWelcome {
		log.Print("SLACK_WELCOME isn't 1, so nobody is welcomed on Slack or added to its channels")
	}
	// The Slack app's bot token, for posting announcements and DMing people
	// about their projects. Without it announcements can be drafted but not
	// sent, and DMs wait (for a day at most) for a token.
	var slackClient *slack.Client
	if token := os.Getenv("SLACK_BOT_TOKEN"); token != "" {
		slackClient = slack.New(slack.Config{Token: token})
	} else {
		log.Print("SLACK_BOT_TOKEN isn't set, so announcements can't be posted to Slack and nobody is DMed about their projects")
	}
	// People new to Crossroads start with the name they go by on Slack.
	if slackClient != nil {
		a.SlackName = func(ctx context.Context, slackID string) (string, error) {
			profile, err := slackClient.Profile(ctx, slackID)
			return profile.Name, err
		}
	}
	// Robert (Primary Reviews), Hack Club's Fraud Squad on Telescreen
	// (api/robert.go): with a key, every approved ship goes to the fraud check
	// and on to Robert. Only the real site sends it ships: dev-db is a copy of
	// the real database (sending its ships would send them twice), and
	// nothing from a test build may reach the Fraud Squad.
	var robertClient *robert.Client
	robertKey, robertSecret := os.Getenv("ROBERT_API_KEY"), os.Getenv("ROBERT_WEBHOOK_SECRET")
	switch {
	case robertKey == "":
		log.Print("ROBERT_API_KEY isn't set, so Crossroads' own fraud reviewers do every fraud check")
		robertSecret = ""
	case devMode || strings.TrimSuffix(publicURL, "/") != realSite:
		log.Print("ROBERT_API_KEY is set, but only the real site sends ships to Robert")
		robertSecret = ""
	default:
		robertClient = robert.New(robert.Config{Token: robertKey})
		if robertSecret == "" {
			log.Print("ROBERT_WEBHOOK_SECRET isn't set, so Robert's rejections only arrive when Crossroads reads each ship again (every 15 minutes)")
		}
	}
	// HCB (api/hcbgrants.go): grants go out as card grants from the
	// Crossroads org. HCB has no sandbox, so every call moves real money and
	// emails a real person: only the real site talks to it. dev-db is a copy
	// of the real database, with everyone's real pending grant orders in it.
	var hcbClient api.HCBClient
	var hcbKey []byte
	hcbID, hcbSecret := os.Getenv("HCB_CLIENT_ID"), os.Getenv("HCB_CLIENT_SECRET")
	hcbOrg := cmp.Or(os.Getenv("HCB_ORG"), "ysws-crossroads")
	switch {
	case devMode:
		// The fake HCB at /dev/hcb, whatever HCB_CLIENT_ID says: a dev
		// build never gets near the real one.
		hcbClient = hcb.New(hcb.Config{
			ClientID: "dev", ClientSecret: "dev-secret", BaseURL: "http://localhost" + addr + "/dev/hcb",
			RedirectURL: strings.TrimSuffix(publicURL, "/") + "/api/admin/hcb/callback",
		})
		hcbKey = api.HCBTokenKey("dev-secret")
		log.Print("DEV_MODE is on, so grants go to the fake HCB at /dev/hcb")
	case hcbID == "" || hcbSecret == "":
		log.Print("HCB_CLIENT_ID and HCB_CLIENT_SECRET aren't set, so grants are only sent by hand")
	case strings.TrimSuffix(publicURL, "/") != realSite:
		log.Print("HCB_CLIENT_ID is set, but only the real site sends grants through HCB")
	default:
		hcbClient = hcb.New(hcb.Config{
			ClientID: hcbID, ClientSecret: hcbSecret,
			RedirectURL: cmp.Or(os.Getenv("HCB_REDIRECT_URL"), realSite+"/api/admin/hcb/callback"),
			Scopes:      cmp.Or(os.Getenv("HCB_SCOPES"), "restricted card_grants:read card_grants:write"),
		})
		hcbKey = api.HCBTokenKey(cmp.Or(os.Getenv("HCB_TOKEN_KEY"), hcbSecret))
	}
	// Lapse timelapses for reviewers: read-only, public and unlisted ones
	// only, so it needs no key. LAPSE_PROGRAM_KEY, a program key from Lapse's
	// admins with timelapse:read and admin:read, makes it find unlisted ones
	// without the maker linking them. Dev mode fakes it (devlapse/), with a
	// made-up key, so the real one never goes there.
	lapseConfig := lapse.Config{BaseURL: os.Getenv("LAPSE_API_URL"), ProgramKey: os.Getenv("LAPSE_PROGRAM_KEY")}
	if devMode {
		lapseConfig.BaseURL = "http://localhost" + addr + "/dev/lapse"
		lapseConfig.ProgramKey = "pk_lapse_dev"
	}
	apiRoutes := &api.API{
		Pool:          pool,
		Queries:       db.New(pool),
		Hackatime:     hackatime.New(hackatimeConfig),
		Lapse:         lapse.New(lapseConfig),
		HCA:           hcaClient,
		StampsPerHour: stampsPerHour,
		Uploads:       uploadStore,
		HoursStart:    hoursStart,
		CommunityGoal: communityGoal,
		SaleEnd:       saleEnd,
		// Off unless set. Sidekick is Hack Club's review platform; see
		// api/sidekick.go and planning/REVIEW_FLOW.md.
		SidekickSecret:  sidekickSecret,
		PrereviewToken:  os.Getenv("PREREVIEW_TOKEN"),
		PublicURL:       publicURL,
		GitHub:          github.New(githubConfig),
		Links:           links,
		Unified:         unifiedLookup,
		Slack:           slackClient,
		AnnounceChannel: announceChannel,
		DMRedirect:      dmRedirect,
		ReviewChannel:   reviewLeadersChannel,
		ReportsChannel:  reportsChannel,
		JoinChannel:     joinChannel,
		MemberChannels:  memberChannels,
		Cachet:          cachet.New(""),

		Robert:              robertClient,
		RobertWebhookSecret: robertSecret,

		HCB:         hcbClient,
		HCBOrg:      hcbOrg,
		HCBTokenKey: hcbKey,
	}

	// New people are welcomed on Slack (api/welcome.go), once it's on.
	if slackWelcome {
		a.SignedUp = apiRoutes.Welcome
	}

	// Price locks are refunded if the tickets sell out before they're used.
	go apiRoutes.RunPriceLockRefunds(ctx, 10*time.Minute)

	// Tickets, Please's DMs about people's projects (api/dms.go).
	go apiRoutes.RunProjectDMs(ctx, 15*time.Second)
	// Its welcomes: new people into #crossroads, and everyone there into
	// #crossroads-station and #crossroads-help (api/welcome.go), once it's on.
	if slackWelcome {
		go apiRoutes.RunSlackChannels(ctx, 2*time.Minute)
	}
	// And its posts of the top reviewers (api/reviewleaders.go).
	go apiRoutes.RunReviewLeaders(ctx, 10*time.Minute)
	// The review derby's results and boxes (api/derby.go).
	go apiRoutes.RunDerby(ctx, time.Minute)

	// Ships to and from Robert, when it's on (api/robert.go).
	go apiRoutes.RunRobert(ctx, time.Minute)

	// Participants riding the landing page's trains (api/riders.go).
	go apiRoutes.RunRiders(ctx, 10*time.Minute)
	// Reviewer pay in tickets, when a superadmin has switched it to
	// automatic (api/compensation.go).
	go apiRoutes.RunReviewTicketPayouts(ctx, 10*time.Minute)
	// Grants as HCB card grants a day after they're bought, when a
	// superadmin has switched it to automatic (api/hcbgrants.go).
	go apiRoutes.RunHCBGrants(ctx, 10*time.Minute)
	// Reviewer bonus tickets as they're earned (api/reviewbonuses.go).
	go apiRoutes.RunReviewBonuses(ctx, time.Minute)
	// New ships offered to the reviewers waiting for one (api/offers.go).
	go apiRoutes.RunOffers(ctx, 2*time.Second)
	// Hard rejects nobody checked in two days are upheld (api/hardrejects.go).
	go apiRoutes.RunHardRejectAutoUphold(ctx, 10*time.Minute)
	// Repo languages GitHub couldn't give when a project shipped, for the
	// review queue's filter (api/languages.go).
	go apiRoutes.RunRepoLanguages(ctx, 30*time.Minute)

	// Each project's Hackatime time per day, for the admin activity page.
	poller := &activity.Poller{Pool: pool, Queries: db.New(pool), Hackatime: apiRoutes.Hackatime, Start: hoursStart}
	go poller.Run(ctx, 30*time.Minute)

	// Off unless there's a token, so a dev server doesn't write test data into
	// the real base. Never in dev mode either: the sync ticks "Submit to
	// Unified YSWS", and test ships must never reach the Unified YSWS DB.
	if token := os.Getenv("AIRTABLE_TOKEN"); devMode && token != "" {
		log.Print("DEV_MODE is on, so the Airtable sync is off even though AIRTABLE_TOKEN is set: nothing goes to Airtable or the Unified YSWS DB")
	} else if token != "" {
		baseID := os.Getenv("AIRTABLE_BASE_ID")
		if baseID == "" {
			log.Fatal("AIRTABLE_BASE_ID has to be set along with AIRTABLE_TOKEN")
		}
		syncer := &airtablesync.Syncer{
			Queries:    db.New(pool),
			Airtable:   airtable.New(airtable.Config{Token: token, BaseID: baseID}),
			HoursStart: hoursStart,
		}
		go syncer.Run(ctx, 30*time.Second)
	} else {
		log.Print("AIRTABLE_TOKEN isn't set, so nothing is being copied to Airtable")
	}

	r := chi.NewRouter()
	// Which days each person uses the platform, for the admin activity page.
	visits := &activity.Visits{Queries: db.New(pool)}
	// visits.Record goes before LoadAccessToken, so an assistant using an
	// access token (api/mcp.go) doesn't count as the person visiting.
	r.Use(middleware.Logger, middleware.Recoverer, sameOrigin, a.LoadSession, visits.Record, a.LoadAccessToken)
	// Every write to /auth and /api by someone signed in, or Sidekick, goes in
	// the audit log (package audit). The Slack bot's clicks have their own
	// table, and /dev is only local.
	requests := &audit.Requests{Queries: db.New(pool)}
	// The MCP server's tools make their API requests through it too.
	apiRoutes.Audit = requests.Record
	r.Group(func(r chi.Router) {
		r.Use(requests.Record)
		r.Mount("/auth", a.Routes())
		r.Mount("/api", apiRoutes.Routes())
	})
	r.Handle("/uploads/*", http.StripPrefix("/uploads", uploadStore.Files()))
	// Clicks on the Slack bot's buttons (slackbot/). Off unless the secret it
	// shares with the bot is set.
	if secret := os.Getenv("SLACK_CLICKS_SECRET"); secret != "" {
		r.Method("POST", "/slack/clicks", &slackclicks.Handler{Queries: db.New(pool), Secret: secret})
	}
	if devMode {
		r.Get("/dev/login", a.DevLogin)
		// Made-up repos for "dev-…" owners; real ones are read from GitHub.
		r.Mount("/dev/github", (&devgithub.Fake{Created: hoursStart.AddDate(0, 0, -30), HoursStart: hoursStart,
			Real: "https://api.github.com", Token: os.Getenv("GITHUB_TOKEN")}).Routes())
		r.Mount("/dev/hcb", devhcb.New().Routes())
		r.Mount("/dev/lapse", devlapse.New().Routes())
		r.Mount("/dev/hackatime", devhackatime.New(cmp.Or(os.Getenv("DEV_HACKATIME_FILE"), "data/devhackatime.json")).Routes())
		r.With(auth.RequireUser).Post("/dev/box", apiRoutes.DevGrantBox)
		r.With(auth.RequireUser).Post("/dev/stamp", apiRoutes.DevGiveStamp)
	}

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	log.Printf("listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, r))
}

// sameOrigin refuses a write that a browser sent from another origin: a page
// on another hackclub.com subdomain is same-site, so SameSite=Lax still sends
// the session cookie with its forms. Requests that aren't from a browser
// (Sidekick, the Slack bot, scripts) have no Origin or Sec-Fetch-Site and
// pass; they have no cookie to ride on.
func sameOrigin(next http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respond.Error(w, http.StatusForbidden, "That request came from another site.")
	}))
	return protection.Handler(next)
}

// runsLocally reports whether this looks like a developer's machine: sign-in
// redirects to plain http on a loopback address, and it isn't in a Kubernetes
// pod (Orchard runs everything in one).
func runsLocally(redirectURL string) bool {
	u, err := url.Parse(redirectURL)
	if err != nil || u.Scheme != "http" || os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return false
	}
	if strings.EqualFold(u.Hostname(), "localhost") {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}
