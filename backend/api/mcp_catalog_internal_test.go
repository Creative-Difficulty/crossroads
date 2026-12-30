package api

import (
	"encoding/json"
	"github.com/scherepi/crossroads-backend/auth"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"
)

// Every route is a tool or says why not, and every tool is well formed.
func TestMCPCatalogCoversRoutes(t *testing.T) {
	tools, errs := routeTools()
	for _, err := range errs {
		t.Error(err)
	}
	if len(tools) < 100 {
		t.Errorf("only %d route tools", len(tools))
	}
	for _, tool := range tools {
		if len(tool.tool) > 64 || strings.ToLower(tool.tool) != tool.tool {
			t.Errorf("tool name %q", tool.tool)
		}
		// Anything that changes something other people see, or that's money,
		// asks first: every staff write does.
		// Every admin and superadmin write, and a review decision, waits for
		// its owner to approve it on the site. A reviewer's queue work (claim,
		// skip, release, notes) doesn't: it decides nothing, and they'd be
		// approving every click.
		staffWrite := (strings.HasPrefix(tool.scope, "admin:") || tool.scope == auth.ScopeSuperadmin) && tool.route.Method != "GET"
		if (staffWrite || tool.tool == "review_decide") && !tool.approve && noApproval[tool.tool] == "" {
			t.Errorf("%s changes things as staff without its owner approving it on the site", tool.tool)
		}
		// Approving on the site stands in for confirmed_by_user: a tool has
		// one or the other.
		if _, ok := tool.schema["properties"].(map[string]any)["confirmed_by_user"]; ok != (tool.confirm && !tool.approve) {
			t.Errorf("%s: confirm %v, approve %v, confirmed_by_user %v", tool.tool, tool.confirm, tool.approve, ok)
		}
		if strings.Contains(tool.route.Pattern, "/hcb/") && tool.route.Method != "GET" && tool.scope != "admin:payouts" && tool.scope != "superadmin" {
			t.Errorf("%s moves money without admin:payouts", tool.tool)
		}
	}
}

func TestOfferRoutesStayOffMCP(t *testing.T) {
	for _, route := range []string{
		"GET /api/review/notify", "PUT /api/review/notify",
		"POST /api/review/offers/{offerID}/accept", "POST /api/review/offers/{offerID}/pass",
	} {
		if entry := mcpCatalog[route]; entry.tool != "" || entry.why == "" {
			t.Errorf("%s must stay on the review page", route)
		}
	}
}

// noApproval are the staff writes that don't wait to be approved, and why.
var noApproval = map[string]string{
	"superadmin_test_announcement": "it goes to the superadmin's own DMs",
}

// mcp_routes_gen.go is what mcpgen makes of the code as it is now.
func TestMCPRoutesUpToDate(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks the whole package")
	}
	out, err := exec.Command("go", "run", "./mcpgen", "-check").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// Emails don't get out in free text, errors included, and a cut-short answer
// is still valid UTF-8.
func TestMCPOutputScrubbed(t *testing.T) {
	err := toolError(`No one is called "orpheus.dino+x@hackclub.com" (ask a.b@c.co.uk)`)
	text := err["content"].([]map[string]any)[0]["text"].(string)
	if strings.Contains(text, "@") || strings.Count(text, hiddenEmail) != 2 {
		t.Errorf("error: %s", text)
	}
	out := toolJSON(map[string]any{"hcb_user_name": "Jane (jane@example.org)", "first_name": "Jane", "handle": "@jane"})
	text = out["content"].([]map[string]any)[0]["text"].(string)
	if strings.Contains(text, "example.org") || !strings.Contains(text, "@jane") {
		t.Errorf("JSON: %s", text)
	}
	// Next to an escape, and the text is still JSON.
	out = toolJSON(map[string]any{"note": "hi\nbob@example.com <alice@example.org>"})
	text = out["content"].([]map[string]any)[0]["text"].(string)
	if !json.Valid([]byte(text)) || strings.Contains(text, "example.") || strings.Count(text, hiddenEmail) != 2 {
		t.Errorf("escaped: %s", text)
	}
	if v := mcpRedact(map[string]any{"first_name": "Jane", "phone_number": "1"}).(map[string]any); v["first_name"] != redactedText || v["phone_number"] != redactedText {
		t.Errorf("redacted: %v", v)
	}
	// The review panel's legal names, under the names its rows give them.
	for _, k := range []string{"owner_first_name", "owner_last_name", "maker_first_name", "maker_last_name"} {
		if v := mcpRedact(map[string]any{k: "Jane"}).(map[string]any); v[k] != redactedText {
			t.Errorf("%s: %v", k, v[k])
		}
	}
	long := toolJSON(strings.Repeat("é", mcpMaxOutput))
	if text := long["content"].([]map[string]any)[0]["text"].(string); !utf8.ValidString(text) || len(text) > mcpMaxOutput+200 {
		t.Errorf("cut %d bytes, valid %v", len(text), utf8.ValidString(text))
	}
}
