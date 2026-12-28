package pinesandbox

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
)

// TestFacade_TokenRouting_Comprehensive asserts the ct_ vs ps_ choice for each
// token-bearing facade wrapper — the facade's core authorization decision. A coord
// stub records the bearer it received per (method, path); we call every
// wrapper (ignoring response-parse errors — only the sent token matters) and check
// each against its expected token class:
//   - Computer-level ops + agent MUTATIONS + the control patch + the skills-authoring
//     mutations (learn/teach/refine/author/cancel) + desktop-token mint → the
//     Computer's ct_ (the operator surface)
//   - session-scoped reads + drive + files/artifacts/tabs → ps_
//   - routes that accept either token (control state/notify/events, handoffs, agent
//     reads, files, artifacts, observe, author events) → the handle's ps_, and the ct_
//     for a handle read without one (checked separately below)
//
// The expected token for each route is the COORD's contract, not the SDK's: it
// must match RouteClass in components/session-coordinator/pkg/server/route_classify.go
// (RequiresComputerToken → ct_; Drive → ps_; Read/ControlRead → either). When the
// coord's class for a route changes, fix the wrapper AND re-pin here against that —
// do NOT pin to whatever the wrapper currently sends (that masked the original bug).
// A wrong token in any single wrapper fails here.
func TestFacade_TokenRouting_Comprehensive(t *testing.T) {
	const ct, ps = "ct_tok", "ps_tok"
	var mu sync.Mutex
	auth := map[string]string{}
	record := func(r *http.Request) {
		mu.Lock()
		auth[r.Method+" "+r.URL.Path] = bearerToken(r)
		mu.Unlock()
	}
	coordSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(r)
		if r.URL.Path == "/v1/capabilities" {
			fmt.Fprint(w, `{"protocols":{"agent":[2]}}`)
			return
		}
		if r.URL.Path == "/sessions" && r.Method == "POST" {
			fmt.Fprintf(w, `{"session":{"name":"s1","token":%q}}`, ps) // give the Session its ps_
			return
		}
		if strings.HasSuffix(r.URL.Path, "/events") {
			// One SSE frame so an event iterator yields once and the caller can break
			// after a single (token-recording) request rather than reconnect-looping.
			// event: makes it a control event too (a typeless frame is skipped there), and
			// the result type ends the finite author feed.
			fmt.Fprint(w, "id: 1\nevent: controller_changed\ndata: {\"type\":\"result\"}\n\n")
			return
		}
		switch path.Base(r.URL.Path) {
		case "learn", "teach", "refine":
			fmt.Fprint(w, `{"author_session":"au1"}`) // the blocking verbs follow this run's events
			return
		}
		fmt.Fprint(w, `{}`) // minimal; parse may fail downstream — we only assert the token
	}))
	defer coordSrv.Close()

	conn := buildTestConnection(t, "http://unused", coordSrv.URL)
	comp := newComputer("c1", make([]byte, 32))
	if err := comp.adopt(conn, "sb-1", ct, "running"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sess, err := comp.CreateSession(ctx, CreateSessionOptions{})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	noBytes := func([]byte) error { return nil }
	noEvent := func(map[string]any) error { return nil }

	// Call every wrapper (errors ignored — the request + its token were already sent).
	_, _ = sess.Exec(ctx, "x", ExecOptions{}, noEvent)
	_, _ = sess.ListFiles(ctx, ListFilesOptions{})
	_, _ = sess.ReadFile(ctx, "f")
	_, _ = sess.WriteFile(ctx, "f", []byte("b"))
	_, _ = sess.ListArtifacts(ctx, "")
	_, _ = sess.ReadArtifact(ctx, "a1")
	if rc, err := sess.OpenArtifact(ctx, "a1"); err == nil {
		_ = rc.Close()
	}
	if rc, err := sess.OpenFile(ctx, "f"); err == nil {
		_ = rc.Close()
	}
	_, _ = sess.ZipArtifacts(ctx, "")
	_, _ = sess.UploadArtifact(ctx, "o", []byte("b"))
	_, _ = sess.ListTabs(ctx)
	_, _ = sess.CreateTab(ctx, "https://x", "")
	_, _ = sess.PatchTab(ctx, "t1", PatchTabOptions{})
	_ = sess.CloseTab(ctx, "t1")
	_, _ = sess.ControlState(ctx)
	_, _ = sess.UpdateControl(ctx, ControlPatch{ActorType: "user_click"}, PatchControlOptions{IfMatch: "v1"})
	_ = sess.NotifyHuman(ctx, "r", "", "v1")
	_, _ = sess.ListHandoffs(ctx, 0, "")
	_, _ = sess.GetHandoff(ctx, "h1")
	for _, err := range sess.ControlEvents(ctx, "") {
		_ = err
		break // one request is enough to record the token
	}
	_, _ = sess.Epoch(ctx)
	_ = sess.Focus(ctx)
	_ = sess.RecreateTerminal(ctx)
	_, _ = sess.Learn(ctx, "")
	_, _ = sess.Teach(ctx, "g", TeachOptions{})
	_, _ = sess.Refine(ctx, "sk", 1, "tighten")
	_, _ = sess.AuthorSkill(ctx, "sk", "md", "why", AuthorSkillOptions{})
	_, _ = sess.AuthorEvents(ctx, "au1", "", noBytes)
	_, _ = sess.CancelAuthor(ctx, "au1")
	_, _ = sess.Agent().Status(ctx, TaskOptions{})
	_, _ = sess.Agent().Turns(ctx, TaskOptions{})
	_, _ = sess.Agent().Wait(ctx, "turn_t_1", 0)
	for _, err := range sess.Agent().Events(ctx, "", EventsOptions{}) {
		_ = err
		break
	}
	_, _ = sess.Drive().Observe(ctx)
	_, _ = sess.Drive().ComputerUse(ctx, "click", nil)
	_, _ = sess.Drive().UploadFile(ctx, "#f", "p")
	// agent mutations + desktop-token → ct_
	_, _ = sess.Agent().Run(ctx, "g", RunOptions{})
	_, _ = sess.Agent().Steer(ctx, "turn_t_1", "s", SteerOptions{})
	_, _ = sess.Agent().Answer(ctx, "turn_t_1", "ans", AnswerOptions{})
	_, _ = sess.Agent().Cancel(ctx, "turn_t_1")
	_, _ = sess.Agent().Reset(ctx, TaskOptions{ExpectedTaskID: "t1"})
	_, _ = sess.DesktopToken(ctx)
	// Computer-level → ct_
	_, _ = comp.Session(ctx, "s1")
	_, _ = comp.Sessions(ctx)
	_ = comp.DestroySession(ctx, "s2", false)
	_, _ = comp.ListSkills(ctx)
	_, _ = comp.GetSkill(ctx, "sk1")
	_, _ = comp.ListSkillDrafts(ctx)
	_, _ = comp.ListSkillVersions(ctx, "")
	_, _ = comp.ListSkillVersions(ctx, "sk1")
	_, _ = comp.GetSkillVersion(ctx, "sk1", "1")
	_, _ = comp.ActivateSkill(ctx, "sk1", "1")
	_, _ = comp.DeactivateSkill(ctx, "sk1")
	_, _ = comp.SetSkillEnabled(ctx, "sk1", false)
	_, _ = comp.Capabilities(ctx)
	_, _ = comp.DeleteSkillVersion(ctx, "sk1", "1")
	_, _ = comp.LatestSnapshot(ctx)
	_, _ = comp.Capture(ctx)
	_, _ = comp.ListPasskeys(ctx)
	_ = comp.DeletePasskey(ctx, "cred")
	_, _ = comp.PendingPasskeyCeremonies(ctx)
	_ = comp.ApprovePasskeyCeremony(ctx, "pwc_abc")
	_ = sess.DeclarePasskeyIntent(ctx, "example.com")
	// canonical forms of the deprecated Computer methods above, and the newer verbs
	skills := comp.Skills()
	_, _ = skills.List(ctx)
	_, _ = skills.Version(ctx, "sk1", 2)
	_, _ = skills.Activate(ctx, "sk1", 2)
	_, _ = skills.DeleteVersion(ctx, "sk1", 2)
	_, _ = comp.Snapshot(ctx)
	_, _ = comp.Checkpoint(ctx)
	_, _ = comp.OrphanTabs(ctx)
	_ = comp.CloseOrphanTab(ctx, "T9")
	_, _ = sess.Agent().EventsPage(ctx, EventsPageOptions{})
	_, _ = sess.StartLearn(ctx, "")
	_, _ = comp.ArtifactLink(ctx, "reports/q3.pdf", 0)

	expect := map[string]string{
		// ps_ (session-scoped)
		"POST /sessions/s1/exec":                        ps,
		"GET /v1/sessions/s1/files/list":                ps,
		"GET /v1/sessions/s1/files":                     ps,
		"PUT /v1/sessions/s1/files":                     ps,
		"GET /v1/sessions/s1/artifacts":                 ps,
		"GET /v1/sessions/s1/artifacts/a1":              ps,
		"GET /v1/sessions/s1/artifacts/zip":             ps,
		"POST /v1/sessions/s1/artifacts":                ps,
		"GET /sessions/s1/tabs":                         ps,
		"POST /sessions/s1/tabs":                        ps,
		"PATCH /sessions/s1/tabs/t1":                    ps,
		"DELETE /sessions/s1/tabs/t1":                   ps,
		"GET /v1/sessions/s1/control":                   ps,
		"PATCH /v1/sessions/s1/control":                 ct,
		"POST /v1/sessions/s1/control/notify":           ps,
		"GET /v1/sessions/s1/handoffs":                  ps,
		"GET /v1/sessions/s1/handoffs/h1":               ps,
		"GET /v1/sessions/s1/control/events":            ps,
		"GET /sessions/s1/epoch":                        ps,
		"POST /sessions/s1/focus":                       ps,
		"POST /sessions/s1/terminal/recreate":           ps,
		"POST /v2/sessions/s1/learn":                    ct,
		"POST /v2/sessions/s1/teach":                    ct,
		"POST /v2/sessions/s1/refine":                   ct,
		"POST /v1/sessions/s1/skills":                   ct,
		"GET /v2/sessions/s1/skills/author/au1/events":  ps,
		"POST /v2/sessions/s1/skills/author/au1/cancel": ct,
		"GET /v2/sessions/s1/agent":                     ps,
		"GET /v2/sessions/s1/agent/turns":               ps,
		"GET /v2/sessions/s1/agent/turns/turn_t_1":      ps,
		"GET /v2/sessions/s1/agent/events":              ps,
		"GET /v2/sessions/s1/agent/events/page":         ps,
		"POST /v1/sessions/s1/observe":                  ps,
		"POST /v1/sessions/s1/computer-use":             ps,
		"POST /v1/sessions/s1/upload_file":              ps,
		// ct_ (agent mutations + desktop-token)
		"POST /v2/sessions/s1/agent/run":     ct,
		"POST /v2/sessions/s1/agent/steer":   ct,
		"POST /v2/sessions/s1/agent/answer":  ct,
		"POST /v2/sessions/s1/agent/cancel":  ct,
		"POST /v2/sessions/s1/agent/reset":   ct,
		"POST /v1/sessions/s1/desktop-token": ct,
		// ct_ (Computer-level)
		"POST /sessions":                        ct,
		"GET /sessions/s1":                      ct,
		"GET /sessions":                         ct,
		"DELETE /sessions/s2":                   ct,
		"GET /v1/skills":                        ct,
		"GET /v1/skills/sk1":                    ct,
		"GET /v1/skills/drafts":                 ct,
		"GET /v1/skills/versions":               ct,
		"GET /v1/skills/sk1/versions":           ct,
		"GET /v1/skills/sk1/versions/1":         ct,
		"GET /v1/skills/sk1/versions/2":         ct,
		"POST /v1/skills/sk1/activate":          ct,
		"POST /v1/skills/sk1/deactivate":        ct,
		"PUT /v1/skills/sk1/enabled":            ct,
		"GET /v1/capabilities":                  ct,
		"DELETE /v1/skills/sk1/versions/1":      ct,
		"DELETE /v1/skills/sk1/versions/2":      ct,
		"GET /orphans":                          ct,
		"DELETE /orphans/T9":                    ct,
		"GET /state":                            ct,
		"POST /v1/coord/capture":                ct,
		"GET /v1/passkeys":                      ct,
		"DELETE /v1/passkeys/cred":              ct,
		"GET /v1/passkeys/ceremonies":           ct,
		"POST /v1/passkeys/ceremonies/pwc_abc":  ct,
		"POST /v1/sessions/s1/passkeys/intents": ps,
		"POST /v1/artifacts/links":              ct,
		// token-less
	}

	mu.Lock()
	defer mu.Unlock()
	// The SDK ships to customers: every request it sent, having called every
	// wrapper, is a public route.
	for key := range auth {
		if public, ok := publicRoute(t, key); ok && !public {
			t.Errorf("%s is not a public route", key)
		}
	}
	for key, want := range expect {
		got, called := auth[key]
		if !called {
			t.Errorf("%s was never called (routing table drift?)", key)
			continue
		}
		if got != want {
			t.Errorf("%s used token %q, want %q", key, tokClass(got), tokClass(want))
		}
	}
}

// TestFacade_ReadTokenFallsBackToComputerToken: a session handle read without its ps_
// (Computer.Session redacts it) still reads every route that accepts either token, with
// the Computer token, and still sends no token it does not hold.
func TestFacade_ReadTokenFallsBackToComputerToken(t *testing.T) {
	const ct = "ct_tok"
	var mu sync.Mutex
	auth := map[string]string{}
	coordSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth[r.Method+" "+r.URL.Path] = bearerToken(r)
		mu.Unlock()
		switch {
		case r.URL.Path == "/sessions/s1":
			fmt.Fprint(w, `{"session":{"name":"s1"}}`) // the ps_ is redacted on read
		case strings.HasSuffix(r.URL.Path, "/events"):
			fmt.Fprint(w, "id: 1\nevent: controller_changed\ndata: {\"type\":\"result\"}\n\n")
		default:
			w.Header().Set("ETag", `"e1"`)
			fmt.Fprint(w, `{}`)
		}
	}))
	defer coordSrv.Close()
	conn := buildTestConnection(t, "http://unused", coordSrv.URL)
	comp := newComputer("c1", make([]byte, 32))
	if err := comp.adopt(conn, "sb-1", ct, "running"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sess, err := comp.Session(ctx, "s1")
	if err != nil || sess.Token() != "" {
		t.Fatalf("Session = %v (token %q), want a handle without a ps_", err, sess.Token())
	}
	_, _ = sess.ControlState(ctx)
	_ = sess.NotifyHuman(ctx, "mfa", "", "")
	_, _ = sess.ListHandoffs(ctx, 0, "")
	for range sess.ControlEvents(ctx, "") {
		break
	}
	_, _ = sess.ListFiles(ctx, ListFilesOptions{})
	if rc, err := sess.OpenFile(ctx, "f"); err == nil {
		_ = rc.Close()
	}
	_, _ = sess.Agent().Wait(ctx, "t1", 0)
	_, _ = sess.Agent().EventsPage(ctx, EventsPageOptions{})
	_, _ = sess.Drive().Observe(ctx)
	_, _ = comp.TakeControl(ctx, "s1")
	mu.Lock()
	defer mu.Unlock()
	for _, key := range []string{
		"GET /v1/sessions/s1/control", "POST /v1/sessions/s1/control/notify", "GET /v1/sessions/s1/handoffs",
		"GET /v1/sessions/s1/control/events", "GET /v1/sessions/s1/files/list", "GET /v1/sessions/s1/files",
		"GET /v2/sessions/s1/agent/turns/t1", "GET /v2/sessions/s1/agent/events/page", "POST /v1/sessions/s1/observe",
		"PATCH /v1/sessions/s1/control",
	} {
		if got, called := auth[key]; !called || got != ct {
			t.Errorf("%s used %q (called=%v), want the Computer token", key, tokClass(got), called)
		}
	}
}

func tokClass(tok string) string {
	switch tok {
	case "":
		return "<none>"
	case "ct_tok":
		return "ct_"
	case "ps_tok":
		return "ps_"
	default:
		return tok
	}
}
