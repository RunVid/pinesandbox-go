package pinesandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// sdkRoutes is every (METHOD, path-template) the SDK calls across its layers — control
// plane, portal attach-credentials, and the coordinator data plane. CG-4: each must exist
// in the spec (checked by TestRoutes_ConformToSpec against the generated route set, so a
// spec rename/removal of a route the SDK depends on fails CI). The per-method httptest tests
// pin that the methods actually send these paths; this list pins them to the contract.
var sdkRoutes = []string{
	// public Computer lifecycle
	"POST /computer-sandboxes",
	"GET /sandboxes/{id}",
	"DELETE /sandboxes/{id}",
	"POST /sandboxes/{id}/pause",
	"POST /sandboxes/{id}/resume",
	"POST /sandboxes/{id}/stop",
	"PUT /sandboxes/{id}/idle-timeout",
	// portal (control token + attach credentials)
	"POST /v1/control-token",
	"GET /v1/locations",
	"POST /v1/computers",
	"GET /v1/computers/{id}",
	"DELETE /v1/computers/{id}",
	"GET /v1/project-policy",
	"POST /v1/diagnostics",
	"GET /v1/diagnostics/{id}",
	"POST /v1/computers/{id}/attach-credentials",
	"POST /v1/computers/{id}/artifacts/token",
	// coordinator: bind + admin
	"GET /v1/coord/bind-pubkey",
	"POST /v1/coord/bind",
	"POST /v1/coord/capture",
	"GET /state",
	"GET /orphans",
	"DELETE /orphans/{target_id}",
	"GET /v1/passkeys",
	"DELETE /v1/passkeys/{credential_id}",
	"GET /v1/passkeys/ceremonies",
	"POST /v1/passkeys/ceremonies/{ceremony_id}",
	// coordinator: session lifecycle
	"POST /sessions",
	"GET /sessions",
	"GET /sessions/{name}",
	"DELETE /sessions/{name}",
	"POST /sessions/{name}/terminal/recreate",
	"POST /sessions/{name}/focus",
	"GET /sessions/{name}/epoch",
	// coordinator: tabs
	"GET /sessions/{name}/tabs",
	"POST /sessions/{name}/tabs",
	"PATCH /sessions/{name}/tabs/{target_id}",
	"DELETE /sessions/{name}/tabs/{target_id}",
	// coordinator: exec
	"POST /sessions/{name}/exec",
	// coordinator: files + artifacts
	"GET /v1/sessions/{name}/files/list",
	"GET /v1/sessions/{name}/files",
	"PUT /v1/sessions/{name}/files",
	"GET /v1/sessions/{name}/artifacts",
	"GET /v1/sessions/{name}/artifacts/{id}",
	"GET /v1/sessions/{name}/artifacts/zip",
	"POST /v1/sessions/{name}/artifacts",
	"POST /v1/artifacts/links",
	// coordinator: control + handoffs
	"GET /v1/sessions/{name}/control",
	"PATCH /v1/sessions/{name}/control",
	"POST /v1/sessions/{name}/control/notify",
	"GET /v1/sessions/{name}/control/events",
	"POST /v1/sessions/{name}/desktop-token",
	"GET /v1/sessions/{name}/handoffs",
	"GET /v1/sessions/{name}/handoffs/{handoff_id}",
	// coordinator: agent
	"POST /v2/sessions/{name}/agent/run",
	"POST /v2/sessions/{name}/agent/steer",
	"POST /v2/sessions/{name}/agent/answer",
	"POST /v2/sessions/{name}/agent/cancel",
	"POST /v2/sessions/{name}/agent/reset",
	"GET /v2/sessions/{name}/agent",
	"GET /v2/sessions/{name}/agent/turns",
	"GET /v2/sessions/{name}/agent/turns/{turn_id}",
	"GET /v2/sessions/{name}/agent/events",
	"GET /v2/sessions/{name}/agent/events/page",
	// coordinator: drive
	"POST /v1/sessions/{name}/observe",
	"POST /v1/sessions/{name}/computer-use",
	"POST /v1/sessions/{name}/upload_file",
	"POST /v1/sessions/{name}/passkeys/intents",
	"GET /v1/sessions/{name}/passkeys/ceremonies",
	"POST /v1/sessions/{name}/passkeys/ceremonies/{ceremony_id}",
	// coordinator: skills (served + authoring)
	"GET /v1/skills",
	"POST /v1/skills",
	"DELETE /v1/skills/{name}",
	"GET /v1/skills/{name}",
	"GET /v1/skills/drafts",
	"GET /v1/skills/versions",
	"GET /v1/skills/{name}/versions",
	"GET /v1/skills/{name}/versions/{version}",
	"POST /v1/skills/{name}/activate",
	"POST /v1/skills/{name}/deactivate",
	"PUT /v1/skills/{name}/enabled",
	"GET /v1/capabilities",
	"DELETE /v1/skills/{name}/versions/{version}",
	"POST /v2/sessions/{name}/learn",
	"POST /v2/sessions/{name}/teach",
	"POST /v2/sessions/{name}/refine",
	"POST /v1/sessions/{name}/skills",
	"GET /v2/sessions/{name}/skills/author/{author_id}/events",
	"POST /v2/sessions/{name}/skills/author/{author_id}/cancel",
}

var routeParamRE = regexp.MustCompile(`\{[^}]+\}`)

func normalizeRoute(r string) string {
	parts := strings.SplitN(r, " ", 2)
	if len(parts) != 2 {
		return r
	}
	return parts[0] + " " + routeParamRE.ReplaceAllString(parts[1], "{}")
}

// TestRoutes_ConformToSpec is the CG-4 route gate: every route the SDK calls must exist in
// the spec-derived route set (specs/gen-computer-routes.py → contract/computer-routes.json,
// param-normalized). A spec that renames or removes a route the SDK depends on fails here.
// Skips on the mirror (the contract artifact isn't published with the SDK).
func TestRoutes_ConformToSpec(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "contract", "computer-routes.json"))
	if err != nil {
		t.Skipf("route artifact not present (mirror build): %v", err)
	}
	var specRoutes []string
	if err := json.Unmarshal(b, &specRoutes); err != nil {
		t.Fatalf("parse route artifact: %v", err)
	}
	spec := make(map[string]bool, len(specRoutes))
	for _, r := range specRoutes {
		spec[r] = true
	}

	var missing []string
	for _, r := range sdkRoutes {
		if norm := normalizeRoute(r); !spec[norm] {
			missing = append(missing, r+"  (normalized "+norm+")")
		}
	}
	if len(missing) > 0 {
		t.Fatalf("CG-4: %d SDK route(s) not found in the spec — regenerate the artifact or fix the drift:\n%s",
			len(missing), strings.Join(missing, "\n"))
	}
}

// publicRoute reports whether a request the SDK sent ("METHOD /concrete/path") is one
// of the public routes in contract/computer-routes.json. ok is false on the mirror,
// which doesn't publish the artifact.
func publicRoute(t *testing.T, request string) (public, ok bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "contract", "computer-routes.json"))
	if err != nil {
		return false, false
	}
	var routes []string
	if err := json.Unmarshal(b, &routes); err != nil {
		t.Fatalf("parse route artifact: %v", err)
	}
	for _, r := range routes {
		method, path, _ := strings.Cut(r, " ")
		pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(path), `\{\}`, "[^/]+") + "$"
		reqMethod, reqPath, _ := strings.Cut(request, " ")
		if method == reqMethod && regexp.MustCompile(pattern).MatchString(reqPath) {
			return true, true
		}
	}
	return false, true
}

// TestRoutes_NoDuplicates guards the declared list against accidental copy-paste dupes.
func TestRoutes_NoDuplicates(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range sdkRoutes {
		if seen[r] {
			t.Errorf("duplicate route in sdkRoutes: %s", r)
		}
		seen[r] = true
	}
}
