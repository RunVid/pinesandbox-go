# Pine Computer Go SDK

Pine's server-side Go SDK for the **Computer** — create, start, and drive a Pine
Computer (sessions, Pine's agent, your own agent, shell, files) from a backend.

```
go get go.pinesandbox.io/computer
```

The import path is a stable public vanity path. Pin the current `v0.4.x`
compatibility line: a `v0.4.x` patch release deprecates and never removes, and
removals wait for the next minor version. `v0.3.17` was the one exception; it
removed APIs, as its changelog lists.

The vanity module and its backing mirror are public. No `GOPRIVATE` setting,
GitHub account, or package token is required.

## Create a Computer

A **Computer** is the identity and saved browser state you keep. A **session** is
work inside the running Computer.
[Terms](https://console.pinecomputer.io/docs/how-a-computer-works#terms) defines
the rest.

Import `go.pinesandbox.io/computer` as `pine`. In these examples, `store` is your
application's encrypted database, not an SDK object. Its save methods serialize
with `json.Marshal` and return an error if storage fails. These are steps inside
your handler or worker, using its `ctx`:

```go
client, err := pine.NewClient(pine.ClientOptions{
    Endpoint: os.Getenv("PINE_SANDBOX_ENDPOINT"),
    APIKey: os.Getenv("PINE_SANDBOX_API_KEY"),
})
if err != nil { return err }

creds, err := pine.GenerateCredentials()
if err != nil { return err }
if err := store.SaveCredentials(creds.ID, creds); err != nil { return err }

comp, err := client.CreateComputer(ctx, pine.AttachOptions{Credentials: creds})
if err != nil { return err }
binding, err := comp.Binding()
if err != nil { return err }
if err := store.SaveBinding(creds.ID, binding); err != nil { return err }

sess, err := comp.CreateSession(ctx, pine.CreateSessionOptions{})
if err != nil { return err }
fmt.Println(sess.Name())
// Use sess to drive the browser or run Pine's agent; examples below.
```

| Save | When | Used for |
|---|---|---|
| `Credentials` | Before Create; again if you change keys | Starting this Computer again and decrypting saved state |
| `Binding` | After each successful Create or Start | Reconnecting to the running Computer from any backend |

Both JSON records contain secrets. Keep them encrypted on your backend, never in
a browser. Your project API key also stays backend-only.

Every session has its own browser window, and every option is optional. A session's
agent can use the Computer's [artifacts](#artifacts) only when you create the session
with them: `pine.CreateSessionOptions{ArtifactAccess: pine.ArtifactAccessReadOnly}`
lets it list and read files, and `pine.ArtifactAccessReadWrite` also lets it save and
remove files and make public links. Without it the agent gets none.
`sess.Info().ArtifactAccess` reports a session's access (`pine.ArtifactAccessNone`
from a Computer that doesn't say). Your own access with the project key is unaffected.

## Reuse it from another backend

```go
var creds pine.Credentials
var binding pine.Binding
if err := json.Unmarshal(savedCredentials, &creds); err != nil { return err }
if err := json.Unmarshal(savedBinding, &binding); err != nil { return err }
comp, err := client.ReconnectComputer(ctx, creds, binding)
if err != nil { return err }
state, err := comp.Status(ctx) // e.g. "running", "paused", "resuming"
if err != nil { return err }
fmt.Println(state)
```

Reconnect reconstructs a handle locally. It makes no request, creates nothing,
and does not replay work. Its next call goes to the Computer sandbox the binding
names, even if another backend has since started the Computer again. Store the binding
revision alongside its JSON in your existing Computer record. Save a replacement
only if its revision is newer (or it is the identical binding). After confirmed
Stop, clear it only if the stored revision and sandbox id still match the handle
stopped. Keep that revision and the durable credentials, so delayed replies
cannot revive a stale binding. Session records belong to a binding revision and
cannot be reused after Start.

Also save each session's name and token when it is created. Reconstruct it with
`comp.AdoptSession(savedName, savedToken)`; session lookup redacts that token.
Save agent turn IDs and event cursors with the session. See
[Continuing session work](#continuing-session-work) to wait on an existing turn.

## Stop, Start, Pause or Resume

| Intent | Call | Result |
|---|---|---|
| Finish using compute | `comp.Stop(ctx)` | Attempts a final save, shuts the Computer down and ends its sessions |
| Start a stopped Computer | `client.StartComputer(ctx, creds, opts)` | Runs the Computer from its saved state; create new sessions |
| Keep live memory for later | `comp.Pause(ctx)` | Keeps the Computer and its sessions in memory; requires project opt-in |
| Continue paused work | `comp.Resume(ctx)` | Brings back the paused Computer and its sessions |
| Observe after a connection failure | `comp.Status(ctx)` | Reads state without changing or renewing it |

```go
stopped, err := comp.Stop(ctx)
if err != nil { return err }
if !stopped { return fmt.Errorf("Stop is unconfirmed") }

// Later, at a safe boundary chosen by your application:
comp, err = client.StartComputer(ctx, creds, pine.StartOptions{})
if err != nil { return err }
binding, err = comp.Binding()
if err != nil { return err }
if err := store.SaveBinding(creds.ID, binding); err != nil { return err }
```

Stop waits up to 390 seconds, or the caller's earlier deadline. Cancellation ends
the wait, not accepted work: when ctx is cancelled or expires, Stop returns an
error, and the Stop may already have been submitted. Keep the binding until
release is confirmed. A true result proves release or authoritative absence of
the runtime the handle names, or that the handle has no binding; it does not
prove a successful final save.
Saving is best effort: a failed or unconfirmed save still shuts the Computer down,
and the next Start restores the last saved state. Only older servers keep the
Computer running and return `StopSaveError` when the final save fails or is unconfirmed.

Stop/Start is also how an application updates a Computer. An SDK upgrade or
Pine image rollout does not replace a running Computer. Start can receive a
compatible older warm revision during rollout; it does not guarantee a build.
`AttachComputer`, the older field-based Start, is deprecated: use `StartComputer` with
the saved credentials, and `ReconnectComputer` to reuse a running Computer.

Pause requires project opt-in and a Computer that supports snapshots. Pause/Resume
wait up to six minutes or the caller's earlier deadline. A timeout does not cancel work;
inspect or retry the same operation. A failed Resume never silently Starts a
replacement. Stop can restore a paused Computer before saving it.

Stop/Start restores supported saved browser state, not live tabs, page memory or
session files. Export files first. `Kill` releases compute without an acknowledged
save. `Delete` permanently retires the Computer ID and purges its saved state
after 25 hours; there is no undelete. Stop and Kill retain the identity and saved state.

## Idle timeout and maximum age

`AttachOptions.Timeout` is the inactivity window (default 30 minutes), not an
HTTP request timeout. Work renews it; observation does not. It starts when the
Computer starts, so a one-minute window can expire during slow setup.

When the agent asks a question, nothing happens on the Computer until the answer
arrives, so the countdown keeps running. Choose a timeout longer than a person
may take to reply, or raise it with `SetIdleTimeout` when the question arrives.
A Computer that stops this way saves its state once without confirming it; call
`Stop` yourself when the state matters.

Projects have a lifetime policy unless Pine removed it for one. The standard
allowance is one minute to 24 hours of idle time and seven days of maximum age;
approved project limits can be higher. A project without one has no maximum age
and no idle maximum. A running Computer keeps the terms it started with.
A requested timeout above the allowance, including the SDK default, is rejected.

```go
details, err := comp.SandboxDetails(ctx)
if err != nil { return err }
if details.Lifecycle != nil {
    updated, err := comp.SetIdleTimeout(ctx, time.Hour)
    if err != nil { return err }
    fmt.Println(updated.Lifecycle.IdleTimeoutSeconds, updated.ExpiresAt)
}
```

For a Computer started after enrollment, changing idle timeout takes effect now
while running, or on the next Resume while paused. It cannot extend maximum age or
snapshot retention. Computers started before enrollment keep their previous expiry
clock while paused; those started after use snapshot retention and maximum age. An
identical value does nothing.
After a conflict or lost response,
read SandboxDetails before deciding whether to edit again.

Maximum age includes paused time. Graceful Stop begins twelve minutes before the
hard deadline; expiry is not proof of a final save. Plan Stop/Start at a safe
point before that deadline when you need uninterrupted work.

`SandboxDetails` describes the Computer sandbox the binding names, including
optional `Lifecycle` terms and its opaque `RuntimeRevision`. Nil lifecycle means no
admitted project lifetime policy. `client.ProjectPolicy(ctx)` optionally reads
allowances for future starts; ordinary operations do not require that call. Neither read renews the
Computer. `Retryable` is a pointer: nil means no verdict, not permission to retry.

## Handle failures without replacing live work

- A connection error or `Alive` returning false does not prove the Computer has
  stopped. Read `Status`; its `NotFoundError` confirms that it has.
  A data-plane `SandboxGoneError` alone does not: paused/restoring Computers can
  temporarily have no route.
- `ComputerAlreadyStartedError` names the existing `SandboxID`, `State` and
  `Reason` when Start or Recover finds the Computer already started; nothing was
  released or started. Reconnect with the saved binding, or Stop it first to
  start over. It is not a `SandboxRetainedError`.
- `SandboxRetainedError` names the existing `SandboxID`, `State` and `Reason`
  when Start or Recover cannot replace it; nothing was released or started.
  For `State` `failed`, call `RecoverComputer`, or Stop and then Start; with the
  reason `CaptureTimeout` (`CAPTURE_TIMEOUT` on later servers) `RecoverComputer`
  refuses until the capture settles.
  Otherwise match the ID to your saved binding, or reload the
  latest binding from your database, and Reconnect or Resume; an ID alone cannot
  reconstruct a missing token.
- A Stop timeout is unconfirmed, not canceled. Keep the binding and observe or
  retry Stop. Older servers return `StopSaveError` and retain the source after a
  failed save; current servers still shut the Computer down.
- Serialize Create/Start per Computer. On a binding-revision conflict, reload the
  winner's saved binding instead of retrying with a higher revision.
- An `*AttachCredentialsError` with `Status` 409 and `Code`
  `urn:pinesandbox:problem:idempotency-receipt-expired` means an attach was sent
  again after Portal's receipt for it had expired. Start doesn't send it again
  and shuts the new runtime down, so starting again is safe.
- If a registered Computer's Start reply is lost before saving its binding,
  serialize recovery, call `client.StopComputer(ctx, id)`, then Start separately
  with saved credentials. It stops whichever runtime the Computer's binding
  points to when it's called, which may be one another worker has just started,
  so use it only for this recovery.
- An interrupted first Create can fail before registering the Computer. Stop-by-ID
  then returns success, but Start raises `UnknownComputerError`. For that initial
  creation, retry Create with your saved credentials after confirming the project
  and ID are correct and the identity was not deleted. Do not treat every unknown
  ID as permission to create. A Computer sandbox started before registration may
  run until it expires; Stop-by-ID cannot find it.
- On `AttachAuthorizationCommittedError`, registration has succeeded. Retain its
  credentials when provided and reconcile the registered Computer before Start.
  Private keys cannot be recovered from an ID.

`StartComputer` waits within `ReadyTimeout` while the current Computer runtime is
saving or stopping and refuses the other states, an already started runtime with
`ComputerAlreadyStartedError` and the rest with `SandboxRetainedError`;
[When Start waits or refuses](https://console.pinecomputer.io/docs/integration#when-start-waits-or-refuses)
covers every state. `RecoverComputer(ctx, creds, opts)` is an explicit choice for
a Computer that failed: it shuts the Computer down, then Starts it from saved state.
It accepts possible unsaved-state loss and refuses a running Computer with
`ComputerAlreadyStartedError` and a paused one with `SandboxRetainedError`. If
shutting it down outlasts `ReadyTimeout`,
it returns `*ReadyTimeoutError` and nothing new is started. It never
follows a concurrent newer binding. `(*Computer).Attach` is deprecated: it skips
this check; use `StartComputer` or `RecoverComputer`.

Retries within one call reuse its create ID. A fresh call is a new attempt. A
failed attach shuts down the Computer sandbox it started, on a best-effort
basis; after a process crash, that Computer sandbox runs until it expires.
Longer requested timeouts can leave abandoned compute running longer.

## Timeouts

`AttachOptions.Timeout` sets the inactivity window. `ReadyTimeout` (default 300s)
separately bounds the whole Start: waiting for the current Computer runtime's
release, creating the new one and waiting until it's ready. `BindReadyTimeout`
bounds the following attach. Expiry counts from the start, independently of those
wait budgets. When `ReadyTimeout` runs out, `*ReadyTimeoutError` carries the runtime
waited on (`SandboxID`), `LastState`, `LastReason` and `Waited`; nothing was
attached and the binding is unchanged. It also matches
`errors.Is(err, context.DeadlineExceeded)`, as your own context's deadline does;
`errors.As` tells them apart.
The caller's context can shorten either wait. Defaults and cleanup
semantics are defined in the [attach timeout contract](https://console.pinecomputer.io/spec/computer).
For example, `Timeout: 8 * time.Hour` keeps a long-lived Computer while
`ReadyTimeout: 2 * time.Minute` limits waiting for capacity.

Ordinary requests use a 30s fallback when the caller's context has no deadline.
Failed attach cleanup uses its own 30s context so cancellation does not prevent
shutting down the Computer sandbox it started. This cleanup may extend the time
until attach returns; it is best-effort, and a process crash skips it.

### Slow or interrupted networks

```go
client, err := pinesandbox.NewClient(pinesandbox.ClientOptions{
	Endpoint: "https://pinesandbox.io", APIKey: os.Getenv("PINE_API_KEY"),
	ConnectTimeout: 20 * time.Second, RequestTimeout: time.Minute,
})
```

`ConnectTimeout` (default 10s) bounds opening one connection: the TCP connect,
then the TLS handshake. `RequestTimeout` (default 30s) is the fallback for a
request whose context has no deadline; a turn `Wait` read gets the time the
Computer holds it on top. Raise them for a slow or distant network, for example
behind a proxy whose TLS handshake takes seconds. Connections stay open between
requests, so most requests need no new handshake.

A request whose connection could not be opened never reached Pine, so the SDK
sends it again, three attempts in all, whatever it is. After a fault on an open
connection, only reads, deletes and writes that are safe to repeat are sent
again; the others return a `*pinesandbox.ConnectionError` or
`*pinesandbox.TimeoutError`. A rejected certificate or a host that doesn't exist
is not special-cased: it goes through the same three attempts and returns a
`*pinesandbox.ConnectionError`.

A `ConnectionError` or `TimeoutError` from `Wait`, `Events` or another read means
this process lost the network, not that the turn or the Computer failed. The turn
keeps running: wait again, and don't stop the Computer because of it.

## Continuing session work

Save the session name/token with the binding it belongs to. Any backend can load the two
Computer records, call `ReconnectComputer`, then `AdoptSession`. A handle is not
a source of truth; the records in your database let another process continue.

Agent work is addressed by turn. A turn starts when a run or an answer is
accepted and ends when the agent finishes, fails, is canceled or asks a
question. Every ending is the turn's `Result`, with its usage; a question is
the result's summary (`turn.Question()`), and the answer starts the next turn,
which continues the same goal. Save the turn ID `Run` and `Answer` return in
the record you already keep for the request and wait for that turn. The SDK
does not require the submitting process to stay alive. Any process with the saved
session and turn ID can continue:

```go
// Submit: your saved message ID makes a crashed submitter's retry return the same turn.
turn, err := sess.Agent().Run(ctx, goal, pine.RunOptions{IdempotencyKey: msg.ID})
if err != nil {
	return err
}
store.SaveTurn(msg.ID, turn.TurnID)

// Any worker, any process: wait for the saved turn.
turn, err = sess.Agent().Wait(ctx, msg.TurnID, 30*time.Second)
if err != nil {
	return err
}
switch turn.State {
case pine.TurnRunning, pine.TurnCanceling:
	requeueWait(msg.ID) // the wait expired; the turn is still working
case pine.TurnNeedsInput:
	store.SaveQuestion(msg.ID, turn.TurnID, turn.Question()) // dedupe by turn ID
case pine.TurnAnswered:
	store.SaveTurn(msg.ID, turn.NextTurnID) // already answered elsewhere
default:
	store.SaveResult(msg.ID, turn.State, turn.Result) // summary, files and usage
}

// Answer with the turn ID stored with the question, never the session's latest turn.
next, err := sess.Agent().Answer(ctx, question.TurnID, reply, pine.AnswerOptions{})
if err != nil {
	return err
}
store.SaveTurn(msg.ID, next.TurnID)
```

`Wait` returns once the turn ends, or after the timeout with the turn still
running; it never cancels the turn or follows its successor. A read whose
response was lost, or whose problem is marked retryable, is read again within
the timeout; at the timeout `Wait` returns the turn as it last read it, or the
last error when no read came back (see
[Slow or interrupted networks](#slow-or-interrupted-networks)). Only the session's latest turn can be answered, so starting new
work leaves an open question unanswered. Repeating the same answer returns the
same next turn, and a different answer to an answered turn is a
`/errors/stale-turn` conflict. So `Answer` and `Cancel` resend a lost response
themselves for up to about 30 seconds, honoring `Retry-After`: a network fault,
a `408`, or a gateway `502`, `503` or `504`, which cannot say whether the
Computer acted.
`Run` resends only with an idempotency key (it uses one of its own when you pass
none). If no response arrives, or `ctx` ends while one is outstanding, `Run`
returns a `*pine.RunUnconfirmedError` naming the key: save it and send the run
again with it. Any `503` counts as no response, `ErrLeaseRefreshUnavailable`
included, since it doesn't show whether the Computer acted. After a lost response,
a resend's error, a `*pine.SandboxGoneError` included, comes wrapped in a
`*pine.RunUnconfirmedError` too: check for it first. Pass a key of your
own, such as your message ID, so a fresh process can do the same.
`Steer` is never resent: a conflict at a completion boundary does not prove the
text was not delivered. `Events` is optional progress — the
resumable activity journal for showing steps and screens — not how you learn
that a turn ended.

Tokens split by tier: **`ct_` is your backend's Computer-wide token** — control,
agent + skills-authoring mutations, lifecycle; **`ps_` is the session's own drive + reads**.
The SDK attaches the right one per call.

`Session.Learn`, `Session.Teach` and `Session.Refine` wait for Pine's skill author, usually
30 seconds to 3 minutes, and return the draft or why there is none. To follow the run
yourself, `StartLearn`, `StartTeach` and `StartRefine` return the accepted `*AuthorRun` at
once; read its progress and result through `Session.AuthorEvents(run.AuthorID, …)`. Manage
learned and imported skills through `Computer.Skills()`. Use `Computer.Plugins()`
for bundles and remote tools.

Use `pine.SkillSource{Archive: zipBytes}` for a ZIP or pass a session folder.
For a public GitHub skill, pass the repository and the name in `SKILL.md`.
The Computer saves a copy of the current default branch's skill. No session
or shell is required. Install only skills you trust.

```go
enabled := true
source := pine.SkillSource{Repository: "vercel-labs/agent-skills", Skill: "web-design-guidelines"}
_, err := computer.Skills().Install(ctx, source, pine.InstallSkillOptions{Enabled: &enabled})
if err != nil { return err }
```

To install several skills together, use an [Agent Plugins 1.0](https://github.com/agentplugins/agent-plugins-spec/blob/main/spec/1.0.0.md)
bundle with `plugin.json` and `skills/<name>/SKILL.md` at its root.
For example, `computer.Plugins().Install(ctx, pine.SkillSource{Archive: zipBytes}, pine.InstallPluginOptions{Enabled: &enabled})` enables new skills.
A session folder or a public repository also works. Use the names returned by the
skill list, such as `finance:payroll`. You can select it alongside a standalone
`payroll` skill in the same run. Each has its own enabled state. Retrying
identical content preserves each skill's enabled state.

To update the plugin, pass its installed digest to the same call.
For example, `computer.Plugins().Install(ctx, pine.SkillSource{Archive: zipBytes}, pine.InstallPluginOptions{ExpectedDigest: digest})`.
Skills that remain keep their settings. New skills start disabled unless you enable
them during installation. Missing skills and servers are removed. Use `Plugins.Remove` with the plugin name
and digest from `Plugins.List` to remove the whole plugin.

When a plugin declares a remote MCP server, you can connect it during
installation. All current and future sessions on this Computer can use the
account. Supply an independently approved URL matching the declaration.
For authenticated servers, use a revocable token scoped to this Computer.

```go
connections := pine.PluginConnections{"mail": {URL: approvedURL, AccessToken: token}}
installed, err := computer.Plugins().Install(ctx, pine.SkillSource{Archive: zipBytes},
    pine.InstallPluginOptions{Enabled: &enabled, Connections: connections})
if err != nil { return err }
fmt.Println(string(installed))
```

When updating a plugin, omit `Connections` to keep approvals for unchanged
server names and exact URLs. Disabling a skill leaves tool access unchanged.
`connected_servers` lists configured servers. A provider can still reject
an expired or revoked token.

Keep refresh tokens in your backend. To rotate an access token, pass the
full set of connections to `Plugins.Configure`. The next run or answer can
use the new token. To disconnect every server in the finance plugin, call
`computer.Plugins().Configure(ctx, "finance", pine.PluginConnections{})`.
Check `checkpoint.ok` before relying on changes after restart. An ephemeral
Computer returns `checkpoint.skipped` and saves no state. Revoke old tokens at
the provider, which authorizes each call and enforces write approvals. Tool results can remain in agent history.

Installation requires the Computer token. New imports start disabled unless
you enable them. To replace a standalone import, pass its current digest from the
inventory as `ExpectedDigest`. Replacements keep their enabled state unless
you override it. Check the checkpoint result before relying on a change
across restarts.

`computer.Skills().List(ctx)` includes enabled imports. Select one by name with
`pine.RunOptions{Skills: []string{"web-design-guidelines"}}`.
The agent can use the skill's instructions, scripts and resources.

To inspect a new skill, install it disabled and download the ZIP with
`computer.Skills().Download(ctx, name, digest)`. Enable that copy with
`computer.Skills().SetEnabledWithOptions(ctx, name, true, pine.SetSkillEnabledOptions{ExpectedDigest: digest})`.
If the installed content has changed, the Computer returns a conflict and leaves the switch unchanged.

Use `computer.Skills().Inventory(ctx)` to read enabled and disabled skills in one request. The response
contains `skills` and reports omitted sources in `unavailable_sources`.
Older Computers raise `SkillInventoryUnsupportedError` for this method.

When the Computer answers 401 to the binding's Computer token, the SDK surfaces a typed
`*pine.TokenRejectedError`;
[Troubleshooting](https://console.pinecomputer.io/docs/troubleshooting#tokenrejectederror)
says what to do. The SDK never re-attaches on its own (that would start
the Computer again and invalidate every `ps_`). A rejected session token (`ps_`) is a plain
`*pine.APIError` with status 401. Start requires release or authoritative
absence; it creates a new binding and new sessions. Persist that binding and
reconcile unfinished work instead of replaying mutations automatically.

A Computer that can no longer be reached surfaces as
`*pine.SandboxGoneError`; `errors.As` still reaches its underlying `*pine.APIError`
for host, operation, request id, and wire detail. Reconcile it with `comp.Status(ctx)`:
paused or restoring Computers can't be reached, but they haven't stopped.
A missing session on a live
Computer instead matches `pine.ErrSessionNotFound`, and a control ownership
conflict matches `pine.ErrControlNotHeld`. Once a Stop has begun, whoever sent
it, every call matches `pine.ErrComputerStopped`: follow the Stop with
`comp.Status(ctx)`, then Start. Use `pine.IsRetryable(err)` for the server's
retry judgment; it intentionally does not guess whether an opaque transport
failure or mutation is safe to replay. A lifecycle or Portal answer without
`retryable` is retryable only when it sent `Retry-After`.

## Driving the Computer with an agent

A Computer is a real cloud browser + desktop + shell. There are **three ways** an
agent (or a human) can drive it — pick per task; they share one Computer/Session.

### 1. Delegate mode — Pine's agent drives

You hand a goal; Pine's agent runs the perceive→act loop on the Computer and ends the
turn with a typed outcome, or with a question when it needs input. One persistent task
per session; each `Run` or answer is a turn (the thread is the memory — `Reset` clears it).

```go
ag := sess.Agent()
turn, err := ag.Run(ctx, "Book the cheapest SFO→JFK flight next Friday", pine.RunOptions{})
if err != nil {
	return err // errors.Is(err, pine.ErrSessionBusy) ⇒ a turn is already running
}
store.SaveTurn(sessionID, turn.TurnID) // wait for, answer or cancel this turn by its ID
// Show progress while waiting: every event names its turn.
savedTaskID, cursor := store.LoadAgentCursor(sessionID) // persist the Task and cursor together
task, err := ag.Status(ctx, pine.TaskOptions{})
if err != nil {
	return err
}
if savedTaskID != task.TaskID { cursor = "" }
for ev, err := range ag.Events(ctx, cursor, pine.EventsOptions{ExpectedTaskID: task.TaskID}) {
	if err != nil {
		return err
	}
	if err := store.ApplyAgentEventAndCursor(sessionID, ev); err != nil {
		return err
	}
	switch ev.Type {
	case pine.EventProgress: // the agent explains what it is doing
		if p, ok := ev.Progress(); ok {
			ui.Narrate(ev.TurnID, p.Text)
		}
	case pine.EventActivity: // one row per step, upserted by ID
		if a, ok := ev.Activity(); ok {
			// Title is the Computer's own description, such as "Click “Log in”";
			// Kind and Facts add detail. Every step ends with one outcome,
			// interrupted included.
			ui.UpsertStep(ev.TurnID, a.ID, a.State, a.Title)
		}
	case pine.EventResult:
		if ev.TurnID != turn.TurnID {
			continue // an earlier turn's result, replayed from the cursor
		}
		// The turn ended, possibly with a question: read it with Wait and act on its state.
		ended, err := ag.Wait(ctx, ev.TurnID, 0)
		if err != nil {
			return err
		}
		ui.ShowTurn(ended)
		return nil // an answer opens a new turn: follow that one the same way
	}
}
```

A captured screen carries its matching step when known: `frame.Activity`
is a typed activity snapshot, so a frame read from partial history still has
its action title and outcome. Attach it by activity ID without counting another
outcome or changing completion time. An absent activity means an independent
observation; do not guess from nearby events. A text-only update leaves the last
captured screen and its original attribution visible. Keep historical selection
separate from following new frames; the event ID identifies each image for replay.

`ag.Cancel(ctx, turnID)` cancels the work while that turn is current and returns
it, `canceling` until the agent stops. A waiting question is closed: its turn ends
`canceled` and can no longer be answered. An answered turn's continuation is a
different turn, so canceling the answered one is a `409` (`/errors/stale-turn`);
any other ended turn comes back unchanged. Save each event cursor with its task
ID and resume through
`Events(ctx, cursor, pine.EventsOptions{ExpectedTaskID: savedTaskID})`;
a stale-task error requires a fresh history context rather than reusing the cursor.

Before mounting an agent UI, `comp.RequireAgentProtocol(ctx)` checks that the
current binding serves the public agent protocol. Any agent or authoring call
that reaches a Computer without it returns the same local
`*pine.AgentProtocolUnsupportedError`, which is not an HTTP error: Stop, then
Start the Computer to update it. Authorization, gone-Computer and network errors
keep their original types.

`Status` returns the session's Task and its latest turn, for discovering work;
`Turns` lists the retained turns. Use `pine.TaskOptions{ExpectedTaskID:
task.TaskID}` for `Status`, `Turns` and `Reset`; reset requires the ID. Keep the
Task ID with saved event cursors.

### 2. Your own agent drives

Your own model loop drives the Computer with two primitives: `Observe` (a snapshot
of the active tab — screenshot + the coordinate metadata to map actions) and
`ComputerUse` (one low-level action: click / type / scroll / navigate / key / …).
You own the loop; Pine just executes perception and actions.

```go
drive := sess.Drive()
for {
	obs, err := drive.Observe(ctx) // obs.Screenshot (base64 PNG) + sizes for your model
	if err != nil {
		return err
	}
	action := yourModel.Next(obs) // YOUR agent decides the next step
	if action.Done {
		break
	}
	// params are action-specific, e.g. {"coordinate": [480, 220]} or {"text": "hello"}.
	if _, err := drive.ComputerUse(ctx, action.Verb, action.Params); err != nil {
		return err
	}
}
```

For hand-coded steps, typed helpers wrap the common actions —
`drive.Click(ctx, x, y)`, `drive.TypeText(ctx, s)`, `drive.Key(ctx, "ctrl+a")`,
`drive.Scroll(ctx, x, y, "down", 3)`, `drive.Screenshot(ctx)` — so you don't
hand-build params; the raw `ComputerUse(action, params)` remains the escape hatch
for the long tail.

Mix the two freely on the same session — e.g. delegate a sub-goal, then take over
with your own `ComputerUse` calls, or vice-versa.

### 3. Human handoff — the live desktop in a browser

`Session.Delegate(ctx)` mints a browser-safe envelope (the Computer's host + a
short-lived `dt_` desktop token, **nothing privileged**). Hand it to the browser
and the web SDK (`@pinesandbox/computer-web`) renders the live desktop for a human to
watch or take control:

```go
env, err := sess.Delegate(ctx)       // {ComputerHost (https URI), DesktopToken, …}
if err != nil {
    return err
}
json.NewEncoder(w).Encode(env)       // → your frontend
// In the browser, <pine-desktop>'s delegation function returns this JSON.
```

## Artifacts

A Computer's artifacts are the files it keeps beyond its sessions. Reach them with the
project key whether the Computer is running or stopped. The handle gets one short-lived
storage token from Pine and renews it before it lapses; the files go to and from storage
directly, never through Pine, and uploads and downloads resume after a dropped
connection.

```go
arts := client.Artifacts(creds.ID)
if _, err := arts.Upload(ctx, "inputs/brief.txt", pine.ArtifactFromFile("brief.txt"),
	pine.ArtifactUploadOptions{Note: "the brief"}); err != nil {
	return err // *pine.ArtifactStorageFullError while the Computer is over its limit
}
page, err := arts.List(ctx, pine.ArtifactListOptions{Prefix: "reports/"})
if err != nil {
	return err
}
for _, f := range page.Files { // and page.Folders; page.NextPageToken continues
	fmt.Println(f.Path, f.Size, f.Note)
}
if _, err := arts.Download(ctx, "reports/q3.pdf", "q3.pdf"); err != nil {
	return err // *pine.ArtifactNotFoundError when there is no such file
}
```

`Open` streams a file, `Copy` copies one from another of the project's Computers, and
`Delete` removes one. A running Computer also serves public links to its artifacts:
`comp.ArtifactLink(ctx, "reports/q3.pdf", 24*time.Hour)` returns a URL anyone can
download the file from until it expires or the Computer stops.

This access is yours, with the project key, and doesn't depend on any session. A
session's agent can use the artifacts only when you create the session with
`ArtifactAccess: pine.ArtifactAccessReadOnly` or `pine.ArtifactAccessReadWrite`; by
default it can't.

## Surface

`Client` → `Computer` → `Session`, with `Session.Agent()` (delegate mode) and
`Session.Drive()` (your own agent's primitives). The package godoc is the authoritative
surface reference (`go doc go.pinesandbox.io/computer`), and the wire contract
is the published [API reference](https://console.pinecomputer.io/spec/computer). The
noun/verb set matches the Ruby `pinesandbox` gem (same verbs, presented
idiomatically per language), with Go-idiomatic
conveniences on top: typed constants (`pine.EventActivity`, `Controller*`, …),
option funcs (`TakeControl(ctx, WithForce())`), turn states (`pine.TurnNeedsInput`, …), and computer-use
helpers (`Click`/`TypeText`/`Scroll`/…). Errors are a flat, `errors.As`-able
vocabulary (`errors.go`).

Tokens are never method parameters — the SDK holds the credential ladder (pk_ →
project JWS → ct_ → ps_) and attaches the right one per call. To hand a browser
the desktop, `session.Delegate(ctx)` mints a short-lived view-only `dt_` envelope
carrying nothing privileged.

## Troubleshooting — reporting an issue

[Troubleshooting](https://console.pinecomputer.io/docs/troubleshooting) says what
each common error means and how to fix it.

`client.CreateDiagnostic` asks Pine to investigate a Computer's recorded work and saves a report. It needs no live Computer handle or private keys:

```go
report, err := client.CreateDiagnostic(ctx, pine.DiagnosticOptions{
    ComputerID: savedID,
    Session: savedSessionName, // omit for a lifecycle check only
    IdempotencyKey: diagnosticRequestKey, // preserve across retries of this request
})
if err != nil { return err }
supportReference := report.ID
// Read later. Only poll queued/running reports, with a bounded deadline.
report, err = client.GetDiagnostic(ctx, supportReference)
if err != nil { return err }
if report.Assessment != nil { log.Print(report.Assessment.Message) }
```

Supply a session name to investigate its recorded agent work; omit it for a lifecycle check. The investigation does not operate the application or repeat its work. It produces a private report for Pine support and a separate customer-safe assessment. Optional descriptions provide private context. An unavailable diagnostic does not justify repeating customer work. Requesting a report does not open a human support ticket; share its reference separately when asking Pine for help.

Errors are **self-describing at the resource level**: every `*APIError` from a Computer
response folds the failing Computer + operation into `Error()` — resource first — so a generic
handler that logs only `err` shows WHICH Computer and WHICH call failed with no extra plumbing.
`Host` / `Op` / `RequestID` are also exported fields (the transport-fault `*TimeoutError` /
`*ConnectionError` and the control-plane / token errors carry the same context). The suffix
grammar is uniform `key=value` across the Go and Ruby SDKs: Go names the Computer's
**`host=`** and Ruby its **`sandbox=`** id. `op` is always `<METHOD> <path>` with the query string stripped.
Portal token/attach errors additionally expose `Code` (the stable RFC 9457 problem type)
and optional `Reason`; both are spec-defined and safe to branch on. Raw server exceptions
are never part of those fields.

If `CreateComputer` returns `*AttachAuthorizationCommittedError`, Portal advanced the
binding revision before the attach failed. Retain its non-nil `Credentials` and inspect `SandboxID` before deciding whether
to stop or recover the failed Computer;
their diagnostic formatting redacts both private keys.

```go
if _, err := sess.Agent().Run(ctx, "book the 9am slot", pine.RunOptions{}); err != nil {
    log.Printf("agent run failed: %v", err)
    // => "… (host=<sandbox-id>.computer.<zone>, op=POST /v2/sessions/main/agent/run, request_id=req_abc123)"
    var apiErr *pine.APIError
    if errors.As(err, &apiErr) {
        report(computer.ID(), sess.Name(), time.Now().UTC(), apiErr.Host, apiErr.Op, apiErr.RequestID)
    }
}
```

When you file a report, **lead with the resource spine** — the durable key Pine uses to find
your Computer's records:

1. **`computer_id`** (`computer.ID()`) — WHICH Computer. Add the **session name** (`sess.Name()`)
   and, for an agent-lane issue, the **`task_id`**.
2. A **UTC time window**.
3. **`request_id`** *when you have it* — the precision handle for a single failed call
   (`apiErr.RequestID`, also in the message). A read or stream that fails *without* a response —
   a `*pine.TimeoutError` / `*ConnectionError`, or `ErrStreamLost` after a feed can't
   reconnect — carries no fresh id (a mid-stream `ErrStreamLost` does fold in the last live
   stream's `request_id`); the resource spine above is enough. Every one of these still names the
   failing Computer (`host=…`) + operation (`op=…`) in its message.

## Stored credentials and older integrations

`comp.Credentials()` returns an independent copy, including keys retained for
older saved state. Save credentials before Create and again only after changing
keys. Credentials and bindings use versioned JSON shared with Ruby. Normal
formatting redacts secrets; explicit JSON contains them and needs encrypted storage.

For integrations using older storage or field-based methods:

- `AdoptExisting` remains supported but does not recover capture keys. Retain the
  original complete credentials; prefer Reconnect when both saved records exist.
- Upgrade all readers before writing the shared credentials format: older Go
  readers can omit capture keys. Incomplete records must be completed with the
  original keys or explicitly marked ephemeral; JSON validation rejects ambiguity.
- Use keyed `Credentials` literals. Positional literals from older struct layouts
  may no longer compile.
- Ordinary Computer methods are the integration surface. Control-plane adapters
  and the handles they return are SDK internals.


## Layout

- root package `pinesandbox` — the hand-written facade.
- `internal/base/*` — generic, Computer-agnostic primitives (zone, transport,
  SSE, problem, spec-version); enforced to never import a domain package.
- `internal/{bindhpke,bind,binder,tokens,controlplane,coordinator,artifacts}` — the domain.
- `interop/` — monorepo-only module proving the attach HPKE envelope is byte-
  compatible with the Computer's implementation.

## Develop

> Contributor section — these paths are the Pine **monorepo** layout
> (`sdks/pine-computer/go/`), not the published module. The standalone published
> tree builds with `go test ./...` alone; the conformance/interop gates below
> need the monorepo and are skipped when the module is fetched on its own.

```
go test -race ./...      # unit + conformance gates (route + schema drift)
go vet ./... && gofmt -l .
cd interop && go test ./...   # SDK ⇄ Computer HPKE interop (needs the monorepo)
```

The route/schema conformance gates read the `contract/computer-*.json` artifacts
beside the SDK in the monorepo, regenerated from the OpenAPI specs by
`specs/gen-computer-{routes,schemas}.py` and kept fresh by CI (single-source each
drift axis; machine-check it).
