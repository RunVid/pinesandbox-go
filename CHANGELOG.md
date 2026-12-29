# Changelog

All notable changes to the Pine Computer Go SDK (`go.pinesandbox.io/computer`,
package `pinesandbox`) are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/). The current beta compatibility
line is `v0.4.x`: a patch release deprecates and never removes, and removals wait
for the next minor version (`v0.3.17`, and the release after `v0.3.18` that
renamed the Runtime names to Sandbox, were the exceptions). Review release notes
before adopting a new minor version.

## [0.4.1] — 2026-12-29

### Added

- `Plugins.List`, `Plugins.Install` and `Plugins.Remove` manage Agent Plugins 1.0 bundles. Pass `ExpectedDigest` to install a replacement in one call. Select bundled skills by `plugin:skill` alongside standalone skills. Supply `Connections` at install or use `Plugins.Configure` to manage persistent MCP connections for all sessions on the Computer.

## [0.4.0] — 2026-12-28

### Added

- `Session.AuthorSkill` accepts scripts, references and binary assets alongside the instructions. Read a version to review its files before activation.
- `Skills.SetEnabledWithOptions` can check the installed digest. The existing `Skills.SetEnabled` signature is unchanged.
- Install a ZIP, session folder or named skill from a public GitHub repository in one call. Download, enable, disable or remove installed skills. Pass the installed digest as `ExpectedDigest` to replace a skill.
- `computer.Skills().Inventory(ctx)` returns enabled and disabled skills plus any unavailable sources in one request.

- `TerminalStepTooLarge`: the `terminal_reason` of a turn that stopped because one step produced more
  output than Pine can record for one step, or a screen capture was larger than Pine can record.
  Such a turn used to end `storage_exhausted`, whose summary now says which limit the turn hit:
  the history Pine records for one turn, or a full agent history.

### Changed

- **Breaking:** `Session.Learn`, `Teach` and `Refine` wait for the authoring result, as in the
  other Pine SDKs, and return `*LearnResult` or `*TeachResult` instead of the raw accepted
  run. A run that fails, is canceled or is interrupted returns an error. For the old
  behavior use `StartLearn`, `StartTeach` and `StartRefine`.
- **Breaking:** `IsRetryable` answers the lifecycle server's `retryable` for a control-plane
  error (`*ServerError`, `*ConflictError`, `*CapacityExceededError`, `*CreateRateLimitedError`,
  …); it returned `false` for every one of them. These errors gain `Retryable` and `Reason` (for
  example which lifecycle conflict a 409 is). From a server that doesn't send `retryable`, an
  error is retryable only when the answer set `Retry-After`, as a rate-limited create does.
- **Breaking:** Portal errors (`*AttachCredentialsError`, `*ProjectAccessDenied`,
  `*ControlTokenError` and the rest) gain `Retryable`, Portal's `retryable`, and `IsRetryable`
  answers it. For a Portal 5xx without `retryable` or `Retry-After` (a load balancer's page, for
  example) it answers `false`; it used to answer `true`.
- **Breaking:** `IsRetryable` answers `false` for an attach that did not complete
  (`*AttachAuthorizationCommittedError`, `*BindError`, `*BindTimeoutError`), whatever error it
  wraps; it used to answer the wrapped error's judgment.
- A lifecycle error's text is the problem's `detail`, falling back to `message`.
- Start, Recover and `AttachComputer` resend the attach-credentials request when Portal refuses
  it with `retryable` true (for example 503 `sandbox-check-unavailable`), within
  `BindReadyTimeout`; the first such refusal used to end the call and shut the runtime down.
- `TokenRejectedError`'s message no longer calls a Computer-token 401 `binding_auth_lost`.
- **Breaking:** the control-token mint is sent again only when Portal's answer is retryable (or,
  without `retryable`, has `Retry-After`), not on every `429`/`5xx`.
- **Breaking:** a Portal `408` or `504` answer is the route's error (for example
  `*AttachCredentialsError`, `*ControlTokenError` or `*APIError`), judged like any other Portal
  answer, as in the other SDKs. It used to be a `*TimeoutError`, so
  `errors.As(err, &timeoutErr)` no longer matches it, and a lifecycle wait (Start's readiness
  wait, `Stop`, `Pause`, `Resume`) whose control-token refresh gets a `504` that isn't retryable
  ends with `*ControlTokenError` where it used to keep polling.

### Fixed

- `Stop` and `Client.StopComputer` return success when their Stop conflicts with another client's Stop
  that has already finished, so the Computer is gone or its compute released.
  A conflict with any other state still raises.

## [0.3.22] — 2026-11-18

### Added

- `TerminalSpendLimitReached`: the `terminal_reason` of a turn Pine ended because the Computer's project can't pay for
  more work (it reached its monthly spend limit, or its organization is out of credits) and the
  access the Computer still held ran out. Read the turn's summary for what was done. It isn't a
  fault, and new turns are refused with `ErrLeaseExpired` (403, `reason` `spend_limit_reached`) until credits
  are added or the limit is raised.
- `ErrSpendLimitReached` (`*SpendLimitReachedError`): the one error for a project that can't pay (it reached its monthly spend limit, or its
  organization is out of credits). Start, Recover, resume and an idle-timeout change are refused with
  it before anything is started or changed, and the SDK doesn't retry. Reading, stopping, pausing and
  deleting a Computer still work.

### Changed

- An attach refused because the project can't pay raises `ErrSpendLimitReached`, no longer
  `*ProjectAccessDenied` with `reason` `spend_limit_reached`. Rescue the new error where you handled that
  reason.

## [0.3.21] — 2026-11-12

### Changed

- The default idle timeout is 30 minutes (was five): a Computer started without `Timeout`
  keeps running that long without use. Pass `Timeout: 5 * time.Minute` to keep the old window. A project whose
  maximum idle timeout is under 30 minutes refuses a start that names no timeout.
- `StartComputer` (and `AttachComputer`) and `RecoverComputer` decide from one table whether a
  new Computer runtime may replace the Computer's current one. Start now waits while the current
  runtime is Saving, as it already did while Stopping, and Recover waits on both instead of
  refusing Saving. The wait reads the runtime again until it is released; if it moves to a state
  the table refuses (for example SaveFailed), Start returns `*SandboxRetainedError` at once.
- `ReadyTimeout` (still 300 seconds by default) now covers the whole Start: the wait for the
  current runtime's release, the create, and the new runtime's start. The separate fixed
  90-second release wait is gone. A Stop issued while the Computer is Paused can stay in Saving
  for several minutes, so a Start right after it needs a larger `ReadyTimeout` or gets
  `*ReadyTimeoutError`.
- A release wait that runs out of `ReadyTimeout` returns `*ReadyTimeoutError`, as a new runtime
  that never runs does. It was a bare `context.DeadlineExceeded`, so `err ==
  context.DeadlineExceeded` no longer matches; `errors.Is(err, context.DeadlineExceeded)` does.
- `*ReadyTimeoutError` satisfies `errors.Is(err, context.DeadlineExceeded)`, also for Pause,
  Resume and a new runtime that never runs. `errors.As(err, &timeout)` reaches it only when the
  SDK's budget ran out: when the caller's own context ends first, the call returns the context's
  error.
- A read of the current runtime that fails during the wait with anything but a transient error
  (for example 401, 403 or 500) is returned at once instead of waited out. Nothing was started.
- Recover's refusals return `*SandboxRetainedError`: a runtime with no recorded failure, and
  one whose capture hasn't resolved. They were plain errors.
- `SandboxRetainedError`, `ReadyTimeoutError` and `SandboxFailedError` messages name the
  Computer runtime and its exact state and reason, for example "Start refused: Computer runtime
  rt-1 hasn't been released (state failed, reason STOPPED_UNEXPECTEDLY); nothing was started;
  recover it with RecoverComputer, or Stop it and then Start". A Portal failure other than 401,
  403 and 429 keeps Portal's problem type and detail in its message, so a 409
  `idempotency-receipt-expired` names its code. Code that matches message text needs updating.
- Start and Recover check their options and capture keypairs before they read the current
  runtime, so invalid input never costs a failed runtime its release.
- `StartComputer` and `RecoverComputer` now return `*ComputerAlreadyStartedError` (new, not a
  `*SandboxRetainedError`) when the current runtime is running, pending, allocated or resuming.
  Code that matches `*SandboxRetainedError` with `errors.As` for those states must also handle
  the new type.
- Start's refusal for a SaveFailed runtime, or a Terminated one without `COMPUTE_RELEASED`, now
  names `RecoverComputer` (or Stop and then Start).
- A call that needs a binding on a Computer handle without one (never attached, or
  after `Stop`, `Kill` or `Delete` on that handle) returns a `*BindError`, and
  `errors.Is(err, ErrNotBound)` still matches. It
  returned `ErrNotBound` itself (`Binding`, `SandboxDetails`, `SetIdleTimeout`) or an
  error wrapping it (`Status`, `Pause`, `Resume` and the calls through the Computer
  token, such as `CreateSession`, `Sessions`, `Snapshot` and `ArtifactLink`). An
  `err == ErrNotBound` comparison no longer matches; use `errors.Is`.
- A handle from `AdoptExisting` with an empty Computer token has no binding too:
  `Status`, `Pause`, `Resume`, `SandboxDetails` and `SetIdleTimeout` now return the
  `*BindError` too.
- Its message says why the handle has no binding:
  `pinesandbox: Computer <id>: this handle has no binding (Stop was called on this handle)`
  (or `Kill`, `Delete`), or
  `pinesandbox: Computer <id>: this handle has no binding (it was never attached)`. It
  was `pinesandbox: Computer has no binding`, on some calls followed by the id or by
  `call StartComputer or CreateComputer first`.
- The connect default is 10s (the dial was 30s; the TLS handshake stays 10s).
- A request whose connection could not be opened is sent again, three attempts in
  all, whatever its operation: nothing reached Pine. A creating write such as
  `DesktopToken` or `CreateSession` used to fail at once, and so did `Exec`. After a
  fault on an open connection, only replay-safe requests are sent again, as before.
- A rejected certificate or a host that doesn't exist is not special-cased: it goes
  through the same three attempts as any other connect failure and raises
  `*pinesandbox.ConnectionError`.
- A turn `Wait` read gets the time the Computer holds it on top of the request
  timeout; a 25s hold used to leave 5s of the 30s fallback for the round trip.
- `Wait` that reads through a network fault until its timeout returns the turn as it
  last read it, still running, instead of the error; it returns the error only when
  no read came back. Such an error means this process lost the network, not that the
  turn failed.
- `StartComputer` and `RecoverComputer` read the Computer's binding and current runtime within
  what is left of `ReadyTimeout`. When it runs out there they return `*ReadyTimeoutError` ("The
  Computer's current runtime wasn't read within 5 s; nothing was released or started") instead of
  `*TimeoutError` after up to three 30-second attempts.
- A create that `ReadyTimeout` cut off after it may have reached Pine is sent once more with the
  same `create_id`, and the runtime it names is deleted: Start returns `*ReadyTimeoutError` for it
  instead of `*TimeoutError`, and no runtime is left behind. If that resend fails, the
  `*TimeoutError` stays. A create that answers after `ReadyTimeout` ran out is never bound, even
  when its runtime already runs.

### Added

- `SandboxRetainedError.Reason`.
- `ReadyTimeoutError.LastReason` and `.Waited` (time spent against the budget).
- `SandboxFailedError.Reason`.
- The three error types gained unexported fields, so unkeyed composite literals of them no
  longer compile.
- `ErrComputerStopped` matches the Computer's `409 /errors/computer-stopped`, its answer to every call once a Stop has begun, whoever sent it. It isn't retryable: follow the Stop with `Status`, then Start.
- `TerminalTimeout`, `TerminalIncomplete`, `TerminalStorageExhausted` and `TerminalTerminalMissing`
  (`terminal_missing`, named with the same `Terminal` prefix as the others), so every
  `terminal_reason` the API sends has a constant. The `Terminal*` constants are now generated
  from the API spec; the existing names and values are unchanged.
- `ClientOptions.ConnectTimeout` (default 10s) bounds opening one connection, the
  TCP connect and then the TLS handshake; `ClientOptions.RequestTimeout` (default
  30s) is the fallback for a request whose context has no deadline. Both apply to
  every connection the client opens.
- `ErrStaleTask`, `ErrHistoryExpired` and `ErrEventsUnavailable` match an agent read's answers about its task and history, beside `ErrTaskNotFound`: `409 /errors/stale-task` (a read pinned with `ExpectedTaskID` found another task), `410 /errors/history-expired` (the cursor is older than the kept history) and `503 /errors/events-unavailable` (retry with the same cursor).
- `ErrSessionNameTaken`, `ErrStaleTurn`, `ErrNoPendingRequest`, `ErrTurnNotFound`, `ErrAuthorInFlight`, `ErrSecretInSkill` and `ErrSkillsUnavailable` match more of a Computer's answers: a taken session name, an agent action on a turn that moved on, isn't waiting for an answer or doesn't exist, and a skill that is already being written, holds a secret, or can't be used on this Computer.

### Deprecated

- `(*Computer).Attach`. Use `Client.StartComputer` or `Client.RecoverComputer`, which check the
  Computer's current runtime first.
- `ControlPatch.IdlePaused`. To give a person more time, set a later `IdleDeadline` or
  `IdleDeadlineIn`; a paused hold doesn't keep the Computer running, so the Computer can stop
  while the person works. It is still sent.

### Fixed

- A session's calls after its Computer's `Stop` or `Kill` return a `*BindError` matching
  `errors.Is(err, ErrNotBound)`, as the Computer's own calls do, instead of a
  `SandboxGoneError` from the stopped Computer. A session also follows its Computer to the
  Computer sandbox of a later `Attach`.
- `Run` returns a `*RunUnconfirmedError` when a resend after a lost response gets any
  error, such as a `*SandboxGoneError` because the Computer stopped. It used to return
  that error alone, which read as a run that never started although the first send
  may have started the turn. `errors.As` still reaches the error; check for
  `*RunUnconfirmedError` first.

## [0.3.20] — 2026-10-31

- Return saved deliverables in the existing result `artifacts` list with `root: artifact_store`, `computer_id` and `relative_path`. Use the existing artifact client to download them. Update result handling before enabling session artifact access; workdir entries keep their existing shape.

- Turn usage exposes optional `cost.additional_details` with customer-facing descriptions and amounts, including late settlements.

### Added

- Turn usage includes generic additional customer charges, with unknown amounts
  preserved. Late usage events carry cumulative totals for their original turn;
  provider measurements and audit details remain private.
- `Client.Artifacts(computerID)` reaches a Computer's artifacts, the files it keeps
  beyond its sessions, with the project key, whether the Computer is running or
  stopped. `List` returns an `ArtifactPage`: one page of files (path, size, update
  time, content type and note) and folders under a prefix, with a `NextPageToken`;
  `Upload` saves a local file (`ArtifactFromFile`), bytes (`ArtifactFromBytes`) or an
  `io.ReaderAt` of known size (`ArtifactFromReader`), with an optional content type
  and note; `Download` saves a file to a local path, writing beside it and renaming
  into place; `Open` streams a file; `Copy` copies a file from another of the
  project's Computers; and `Delete` removes one. Uploads and downloads resume after a
  dropped connection, one that moves no bytes for 60 seconds, or a storage 408, 429 or
  5xx other than 501, the same answers every Pine SDK retries, and `List`, `Delete`,
  an upload's start and each step of a `Copy` are sent again after them; a 412, a file
  replaced during a resumed download, is not retryable. The handle gets one short-lived
  storage token from Pine and renews it before it lapses; the files go to and from
  storage directly, never through Pine. A Computer that is unknown, deleted or in
  another project is `*UnknownComputerError`. A `Delete` sent again after a lost response
  succeeds when the first one already removed the file.
- An upload that names no content type gets the type one shared table gives its
  path's extension, such as `application/pdf` for `reports/q3.PDF`, or
  `application/octet-stream` for an extension the table doesn't list. Every Pine SDK
  uses the same table, so an upload gets the same type from any SDK on any machine.
- Artifact paths, such as `reports/q3.pdf`, follow one rule in every Pine SDK and on
  the Computer: 1 to 900 bytes of valid UTF-8, with no control characters and no
  empty, `.` or `..` part between slashes (so no leading, trailing or doubled `/`).
  Any other character is allowed. The artifact methods and `Computer.ArtifactLink`
  return an error for a path outside the rule before sending anything.
- `CreateSessionOptions.ArtifactAccess` chooses what the session's agent may do with
  the Computer's artifacts: `ArtifactAccessReadOnly` lets it list and read files, and
  `ArtifactAccessReadWrite` also lets it save and remove files and make public links.
  The agent can use the artifacts only when you create the session with one of
  these; by default (`ArtifactAccessNone`) it can't. `SessionInfo.ArtifactAccess`
  reports a session's access, `ArtifactAccessNone` from a Computer that doesn't say.
  Your own access with the project key is unaffected.
- `Computer.ArtifactLink(ctx, path, expiresIn)` makes a public link to one of the
  Computer's artifacts. The running Computer serves it until `expiresIn` passes or
  the Computer stops. `expiresIn` is whole seconds from a minute to 30 days, or 0;
  another value returns an error before anything is sent.
- `*ArtifactNotFoundError`, with the `Path` the call named and wrapping the storage
  `*APIError`, when an artifact isn't there, and `*ArtifactStorageFullError`, with
  `UsedBytes` and `LimitBytes`, when `Upload` or `Copy` is refused because the
  Computer's artifacts are over their storage limit. Each refused write checks the
  limit again, so once deletes make room the same handle saves again.

### Changed

- A `412 BINDING_REVISION_CONFLICT` is read from the API's `current_revision`,
  falling back to the deprecated `current_binding_revision` from an older Portal.
  `APIError.CurrentBindingRevision` is renamed `APIError.CurrentRevision` to match
  the API; `BindingRevisionConflictError.CurrentRevision` is unchanged.
- The message of a `*ConnectionError` or `*TimeoutError` no longer repeats the
  request's URL, whose path or query can carry a file's path. It still names the host
  and the operation.
- `RecoverComputer` also recognizes `CAPTURE_TIMEOUT`, the SNAKE_CASE spelling a later server will
  send for `CaptureTimeout`, and refuses to release a Computer sandbox whose Pause is still
  confirming its capture under either spelling. Nothing changes with current servers.
- With servers that use the public status vocabulary, `StopSaveError`'s message is product
  text and no longer says why saving failed; Pine's server logs keep that detail.

### Removed

- `CreateSessionOptions.Browser` and `Blind`, `SessionInfo.Blind`, and
  `DelegateDesktop`'s `browser` argument. Every session gets its own browser window.
  A person enters a password by taking control of the session over the desktop, and
  a task's secrets reach the agent through `$SESSION_SECRETS`.

## [0.3.19] — 2026-10-21

### Added

- `errors.Is` matches `ErrNotBound` for a call on a Computer handle with no
  binding, such as after Stop, and `ErrIdleTimeoutUnsupported` for
  `SetIdleTimeout` on a Computer started without a lifetime policy.
- The module ships its Apache-2.0 `LICENSE`.
- `Session.OpenFile` streams a file in the session's working directory without
  buffering it, such as a file a turn's `Result.Artifacts` names (by its
  `RelativePath`). The caller closes the returned reader.
- `errors.Is` matches `ErrFeatureDisabled` (403 `/errors/feature-disabled`) when
  the project doesn't have the feature a call needs.

### Changed

- **Breaking:** the names for what a started Computer runs in say Sandbox
  again, matching the API's `sandbox_id`. The Runtime names from 0.3.18 are
  removed, with no aliases:
  - `Computer.RuntimeID` → `Computer.SandboxID`
  - `Computer.RuntimeDetails` → `Computer.SandboxDetails`
  - `RuntimeDetails` → `SandboxDetails`
  - `RuntimeLifetime` → `SandboxLifetime`
  - `RuntimeHandle` → `SandboxHandle`
  - `RuntimeGoneError` → `SandboxGoneError`
  - `RuntimeFailedError` → `SandboxFailedError`
  - `RuntimeRetainedError` → `SandboxRetainedError`
  - `RuntimeUnusableError` → `SandboxUnusableError` (`PodPoisonedError` is
    still its deprecated alias)
  - the `RuntimeID` field → `SandboxID` on `Binding`,
    `AttachCredentialsRequest`, `AttachAuthorizationCommittedError`,
    `SandboxFailedError`, `SandboxRetainedError` and `ReadyTimeoutError`
  - `CurrentRuntimeID` → `CurrentSandboxID` on `APIError` and
    `BindingRevisionConflictError`

  The deprecated `Computer.SandboxID`, `SandboxHandle`, `SandboxGoneError`,
  `SandboxFailedError` and `SandboxID` / `CurrentSandboxID` fields are the names
  again and are no longer deprecated; each error and record has one id field. A
  `Binding` logs its id as `sandbox_id` and a `Computer` prints it as `sandbox:`.
  `RuntimeRevision` and `MaxRuntimeAgeSeconds` keep the API's names.
- A `Binding` marshals as schema 2, which names the sandbox id `sandbox_id`.
  Bindings saved as schema 1 (`runtime_id`) still load. Earlier SDKs can't read
  schema 2, so upgrade every process that reads bindings before any of them saves
  one.
- `DelegateDesktop`, `TakeControl` and `ReleaseControl` return an error for an
  empty session name instead of using a session called "main": a Computer has no
  default session.
- The artifact methods (`ListArtifacts`, `ReadArtifact`, `OpenArtifact`,
  `ZipArtifacts` and `UploadArtifact`) return an error that matches
  `ErrFeatureDisabled` (with `errors.Is`) when the project doesn't have the
  `artifacts` feature. Read a turn's files with
  `ReadFile` or `OpenFile` instead.

### Removed

- **Breaking:** `OrphanDownloads`, `ClaimOrphanDownload`, `DiscardOrphanDownload` and the
  deprecated `ListOrphanDownloads` are removed, with the API's `/downloads/orphans` routes. A browser
  download the Computer can't link to a session goes to no session and is deleted
  after an hour. To get a download back, ask for it in the goal: the agent copies
  it into the working directory and lists it in the turn's result.

### Fixed

- `Wait` ends its server-side wait a second before its context's deadline,
  leaving that second for the turn to come back, instead of waiting until the
  deadline and failing with the context's error and no turn.
- `Run` on a context that has already ended sends nothing and returns the
  context's error, rather than a `*RunUnconfirmedError` for a run never sent.
- An event stream on which a read waits 60 seconds without receiving anything,
  not even the Computer's keepalive, is reopened from its cursor instead of
  hanging until the context ends. Time the caller spends handling an event
  doesn't count.
- `CreateComputer` rejects a `CaptureKeypair` or `PriorCaptureKeypairs` option
  for an ephemeral Computer, which saves no state, instead of ignoring it.
- The README's delegate loop ends on the result of the turn it started, not on
  an earlier turn's result replayed from an empty cursor.
- README examples use the `pine` import name throughout and check `Delegate`'s error,
  they say that `AttachComputer` is deprecated in favour of `StartComputer`, and the
  diagnostics section no longer calls diagnostics unreleased.

## [0.3.18] — 2026-10-17

### Added

- `Computer.Skills()` returns the Computer's skill catalog: `List`, `Get`,
  `SetEnabled`, `Drafts`, `Versions`, `Version`, `Activate`, `Deactivate` and
  `DeleteVersion`. Versions are integers.
- `Session.StartLearn`, `StartTeach` and `StartRefine` start an authoring run
  and return the accepted `*AuthorRun` (its `AuthorID`, `TaskID` and, for
  teach, `HandoffID`); follow it with `AuthorEvents`.
- `Computer.TakeControl` and `ReleaseControl` take or release control of a
  session by name (`""` is `main`), with the same options and retry as the
  session's own.
- `Computer.Snapshot` and `Checkpoint`; `Computer.OrphanTabs` and
  `CloseOrphanTab` list and close browser tabs no session owns;
  `Computer.OrphanDownloads` lists unclaimed downloads.
- `AgentMode.EventsPage` reads retained activity a page at a time, after a
  cursor, as an alternative to holding the stream open.
- `Client.RegisterComputer` registers a Computer id ahead of its first attach,
  optionally ephemeral or with a location.
- `ClientOptions.ControlTokenProvider` and `AttachCredentialsProvider` let a
  backend mint project tokens and issue attach credentials itself, so the
  process using the SDK need not hold the project key. With both set,
  `APIKey` is optional; calls that need Portal with the project key (Start,
  Stop by id, Delete, registration, location discovery, project policy and
  diagnostics) then return an error.
- Runtime names, one per concept across the Pine SDKs: `Computer.RuntimeID`,
  `RuntimeHandle`, `RuntimeGoneError`, `RuntimeFailedError`,
  `RuntimeUnusableError` and `SavedStateUnavailableError`, and `RuntimeID`
  fields on `RuntimeFailedError`, `ReadyTimeoutError` and
  `AttachAuthorizationCommittedError` (`CurrentRuntimeID` on
  `BindingRevisionConflictError` and `APIError`). The former fields stay and
  carry the same value.
- Portal errors (`RateLimited`, `ControlTokenError`, `AttachCredentialsError`
  and the rest) carry the response's `Retry-After` as `RetryAfter`.

### Changed

- A browser step's page (`ActivityFacts.Page`, an `ActivityPage`) is the page
  the step ended on, read from the browser's selected tab when the call ends.
  Clicks, reads and fills carry one too, and consecutive steps that ended on
  one page are one visit to it. Before, only a step that navigated carried a
  page, the one it opened. The field and its type are unchanged.
- Requests to a Computer send the token as `Authorization: Bearer` instead of
  `X-Pine-Auth`, as every Pine SDK does.
- `TokenRejectedError` now means only that the Computer rejected the binding's
  Computer token (`ct_`). A 401 on a session token (`ps_`) says nothing about
  the binding and is the plain `*APIError` with status 401.
- Reads that accept either token use the session token when the session
  handle has one, and the Computer token otherwise: control state, the
  notification, control events, handoffs, author events, agent reads
  (`Wait`, `Status`, `Turns`, `Events`, `EventsPage`), files, artifacts and
  `Observe`. Control reads and author events used the Computer token before;
  files, artifacts, agent reads and `Observe` now also work on a handle from
  `Computer.Session` or `Computer.Sessions`, whose session token is redacted.
- `Run`, `Answer` and `Cancel` resend a request whose connection failed at
  once, on the shared backoff (200 ms, then 400 ms), before the slower
  lost-response resend. Every other request Pine marks safe to repeat already
  did. The 30-second resend budget is measured from the first send, so it
  counts those quick retries too and is never overrun.
- `Session.AuthorEvents` resumes a stream that closes or drops before the
  run's result: it reopens from the last event id after the shared reconnect
  backoff and ends at the result, or with `ErrStreamLost` after five
  reconnects in a row that deliver nothing. A frame that is not valid JSON is
  skipped, as on the agent stream. It returns the context's error when the
  context ends first.
- `AgentMode.Wait` pauses up to a second before reading again when a read of
  a running turn returns before the hold it asked for, so it never loops
  without waiting.
- `Session.NotifyHuman` with an empty `ifMatch` reads the current control
  ETag itself.
- Error messages name the Computer's runtime instead of a sandbox or pod.

### Deprecated

These keep working until the next pool minor (0.4):

- `Computer.SandboxID` (use `RuntimeID`), `SandboxHandle` (`RuntimeHandle`),
  `SandboxGoneError` (`RuntimeGoneError`), `SandboxFailedError`
  (`RuntimeFailedError`), `PodPoisonedError` (`RuntimeUnusableError`),
  `BrokerUnreachableError` (`SavedStateUnavailableError`), and the
  `SandboxID` / `CurrentSandboxID` error fields.
- `Computer.ListSkills`, `GetSkill`, `SetSkillEnabled`, `ListSkillDrafts`,
  `ListSkillVersions`, `GetSkillVersion`, `ActivateSkill`, `DeactivateSkill`
  and `DeleteSkillVersion`: use `Computer.Skills()`.
- `Computer.LatestSnapshot` (use `Snapshot`), `Capture` (`Checkpoint`) and
  `ListOrphanDownloads` (`OrphanDownloads`); `Client.AttachComputer` (use
  `StartComputer`).
- `Session.Learn`, `Teach` and `Refine` still return as soon as the run is
  accepted. At the next pool minor they wait for the authoring result, as in
  the other Pine SDKs; use `StartLearn`, `StartTeach` and `StartRefine` for the
  asynchronous form.

### Fixed

- `ActivateSkill` sent the version as a JSON string, which the Computer
  rejects; it now sends the integer the API requires.
- `ControlEvent.ID` comes from the stream's event id, so resuming from a saved
  control event works; it was 0 when the event's body carried no id.
- The project-token mint waits at least the `Retry-After` Pine asks for
  before trying again. A `Retry-After` longer than its 10-second backoff limit
  ends the mint at once with the error, whose `RetryAfter` carries the wait.

## [0.3.17] — 2026-10-17

### Changed

- Agent work is addressed by turn. A turn starts when a run or an answer is
  accepted and ends when the agent finishes, fails, is canceled or asks a
  question. Every ending is the turn's `Result`, with that turn's usage
  (`AgentResult.Usage`); a question is a `needs_input` result whose summary is
  the question, read with `AgentTurn.Question()`. `Run` and `Answer` return the
  `AgentTurn` to save. `Wait(ctx, turnID, timeout)` holds while that turn runs
  and returns it once it ends, or at the timeout with the turn still running;
  it never cancels the turn or follows its successor, and it reads again after
  a lost response or a problem marked retryable. `Answer`, `Steer` and
  `Cancel` take the turn ID. `Answer` starts the turn that continues the same
  goal, and an answered turn names it in `NextTurnID`, so a worker reading an
  old turn never re-presents an answered question. Only the latest turn can be
  answered. `Turns` lists retained turns; `Status` returns the Task with its
  latest turn for discovery. Turn states are named `TurnRunning` through
  `TurnCanceled`; `TerminalNeedsInput` names the question's terminal reason.
- `RunOptions.IdempotencyKey` names a submission: a run repeated with the same
  key returns the turn it admitted. Without one, `Run` uses its own key so its
  retry after a lost response is safe; a fresh process must pass the key it
  saved. Repeating the same answer returns the same next turn. `Cancel` stops a
  running turn and closes a waiting question, which ends its turn canceled;
  canceling an answered turn is a 409 `/errors/stale-turn`, and canceling any
  other ended turn returns it unchanged. So `Answer` and `Cancel` resend a lost
  response for up to about 30 seconds, honoring Retry-After (a network fault, a
  408, or a gateway 502, 503 or 504); `Steer` never does. When no response
  arrives, or the context ends first, `Run` returns a `*RunUnconfirmedError`
  naming the key to send it again with; `APIError.RetryAfter` reads the
  response's Retry-After.
- Removed with the old addressing: `Result` (read the turn's `Result`),
  `AnswerWithOptions`, `AnswerAsk`, `AnswerAskWithOptions`, the
  `ExpectedTurnID` answer and steer options (`Answer` and `Steer` take the turn
  ID and return the `AgentTurn`, as `Cancel` does), the `AgentTask` fields
  `State`, `Reason`, `Goal`, `Context`, `Constraints` and `Usage` (read its
  `Turn`), `CancelOptions`, `ExecutionID`, `CurrentTurnID`, `TurnAttempt`,
  question request IDs, `AgentEvent.Terminal`, `AgentEvent.Ask` and `AgentAsk`
  (the public stream sends no `needs_input` event), `AgentResult.Status`, and
  `AgentDuration.ActiveMs` (no turn includes time waiting for an answer). Every
  event carries its `TurnID`. The run-total `usage.finalized` event is no
  longer sent.
- Removed the native event-kind constants `EventReasoning`, `EventCommand`,
  `EventStep`, `EventNeedsInput`, `EventUsage`, `EventScreenshot` and
  `EventUsageFinalized`: the public stream never sends those kinds.
- Agent and authoring calls require a Computer that serves the public agent
  protocol. `RequireAgentProtocol` checks the current binding before you build
  an agent UI; any other agent or authoring call that reaches a Computer
  without it returns the same `*AgentProtocolUnsupportedError`, a local error
  with no HTTP status, without retrying the request: Stop, then Start the
  Computer to update it. Resource, authorization and gone-Computer errors keep
  their types.
- Move public skill-author admission and cancellation to the V2 agent family.
  Existing session, file and control APIs retain their contracts.
- Memory reset requires the observed Task ID and rejects a stale Task without
  changing the replacement session. `Status`, `Turns` and `Reset` take one
  `TaskOptions` argument.
- Agent operations and authoring streams use the public V2 agent contract.
  It requires a runtime with V2 support; there is no fallback to the native
  trace. Narration arrives as `progress`. `activity` reports each step of the
  agent's work with exactly one outcome (`interrupted` when its turn stopped
  first), a `kind` (browser, command, file, skill or tool), an imperative
  `title` ("Open Home Page – E-Label", "Click “Log in”", "Edit notes.md", "Run
  python3 build_report.py", "Use skill book-flight" for a skill of yours) and
  typed `facts`: the page a browser step opened, the element it acted on, the
  work-directory files it touched, the skill it used and a browser step's
  actions. A command step shows the command it ran: a credential delivered to
  the session reads as its `$NAME`, the session's directories read relative to
  its working directory, and Pine's own directories read as `[Pine]`. Activity
  never carries Pine's tool names or tool-call arguments, command output or
  anything typed into a page. Upsert
  activity rows by `activity_id` and display a title as is.
  The screen arrives as `frame` events (WebP). Command output, reasoning, the
  trace's PNG screenshots and provider metadata are omitted. Ordinary V1 agent
  calls are denied on the new runtime, so upgrade consumers before switching
  pools.
- Native task and event fields (`ThreadID`, `Source`, `Visibility`,
  `TaskState`, `Reason`) are removed. `RunOptions.Context` is a string and
  `Constraints` accepts `*RunConstraints` with `MaxTokens` and `MaxWallMs`
  budgets.
- Creating or starting a Computer that Pine cannot start yet (HTTP 503
  `COMPUTER_CREATE_BUSY`), for example during a burst of the project's
  starts, no longer fails at once. The SDK waits the delay Pine asks for and
  sends the same request again, up to 10 times and never past your context's
  deadline. If Pine is still busy, it returns the error as
  before: a `ServerError` with code `COMPUTER_CREATE_BUSY` and its
  `RetryAfter`.

### Added

- Add `Computer.SetIdleTimeout(ctx, time.Duration)` for enrolled runtimes and expose admitted
  lifecycle limits, scheduled Stop, hard deadline and actual runtime revision.
  Optional project-policy discovery reads the allowance before allocation.
  A legacy runtime is refused before a mutation; conflicts are not replayed.

- `Computer.Binding` and `Client.ReconnectComputer` export/import a versioned live-runtime record alongside durable credentials, preserving retained keys without allocation or network I/O. `RuntimeDetails` exposes the existing lifecycle status metadata without changing `Status`. Start conflicts now expose `RuntimeRetainedError` with the retained runtime ID and state.

- `AgentEvent.Progress`, `AgentEvent.Input`, `AgentEvent.Activity` and
  `AgentEvent.Result` decode the public agent event kinds, alongside
  `ControlChange`. `AgentActivity` carries the step's ID, state, `Kind`,
  optional title and `Facts` (`ActivityFacts`); a malformed title is dropped
  and unknown states kept. New constants name the public event kinds
  (`EventProgress`, `EventActivity`, `EventControllerChanged`) and activity
  states.
- `AgentEvent.Frame` decodes a `frame` event, a picture of the Computer's
  screen taken after a step that may have changed it, into `AgentFrame`
  (media type, size and the decoded image). `AgentMode.Events` with
  `EventsOptions{SkipFrames: true}` reads the stream without frames.
  `EventFrame` names the kind.
- `AgentFrame.Activity` carries the matching step snapshot when attribution is
  available, including in partial history; `ObservedAt` carries capture time.
  Neither creates another step outcome. Frames without activity are independent
  observations; never infer association from event order.
- `ErrCreateRateLimited` matches a create or start refused because the project
  has started as many new Computers in the last minute as it may. Nothing was
  created, and the SDK doesn't retry it. `errors.As` reaches
  `CreateRateLimitedError`, whose `RetryAfter` says how long to wait before
  starting another Computer. `ErrCapacityExceeded` still means the project is
  at its concurrent Computer limit; neither matches the other.
- Runtime lifecycle errors (`ControlPlaneError`, `CapacityExceededError`,
  `ServerError` and the rest) carry the server's `Retry-After` as
  `RetryAfter`, zero when the server sent none.

### Fixed

- Correct event-stream examples: an empty cursor replays retained history,
  and a pending question does not close the stream.
- Treat event-history expiry and journal storage exhaustion as nonretryable errors in the fallback error taxonomy.

## [0.3.16] — 2026-10-14

### Changed

- Waiting for a Computer to start, pause, resume, stop or be deleted returns
  as soon as its state changes instead of polling, still honoring your
  context's cancellation and deadline. A connection dropped during the wait
  reconnects within that deadline. Where Pine doesn't support this yet, the SDK
  polls as before. Saved credentials keep working.
- Error messages and package documentation describe the Computer and its
  runtime. The messages of `SandboxFailedError`, `ReadyTimeoutError`,
  `AttachAuthorizationCommittedError`, `PodPoisonedError`,
  `BrokerUnreachableError` and `SpecVersionMismatch` are reworded; their types,
  fields and `errors.Is`/`errors.As` behavior are unchanged.

### Removed

- `Computer.Health`, which read a route outside the public API.

## [0.3.15] — 2026-10-11

### Added

- `Client.CreateDiagnostic` and `Client.GetDiagnostic` request and read a saved diagnostic of a Computer, with a support reference, using the project key and Computer ID. Naming a session also has Pine's agent review that session's recorded work, without changing anything; otherwise the diagnostic checks the Computer's lifecycle status. A diagnostic never repeats your work or opens a support ticket.

- `Computer.Pause` and `Computer.Resume` keep a Computer's sessions and their
  state while it isn't working, for projects with Pause enabled. Both wait for
  the operation to finish, within a bounded time. A Computer that can't be
  paused says so, and a failed resume never starts a fresh Computer in its
  place.
- `Client.StartComputer` starts a stopped Computer from its saved state.
  It accepts saved `Credentials` plus runtime options. The released
  `AttachComputer(ctx, id, key, opts)` form remains supported.
- `Client.StopComputer(ctx, id)` stops a Computer by id, for cleanup when a
  start's response was lost and you hold no session credentials.
- `Client.RecoverComputer` replaces a Computer whose runtime failed: it releases
  the failed runtime and starts again from the last saved state. It never
  stands in for `Resume`.
- `Computer.Status(ctx)` reads a saved Computer's state (running, paused,
  recovering or stopped) without changing it. Lookup errors stay distinct from
  those states and never trigger a replacement.

- `Credentials` supports JSON storage shared with Ruby, including retained capture
  and state keys and ephemeral mode. `Computer.Credentials()` returns a copy.
  Save before Create and after changing keys; Start reads the binding revision.
  Complete persistent records from the released Go JSON format remain readable.
  New writes use the shared schema: upgrade all readers first, because old Go
  readers silently omit the capture keypair. JSON encoding and decoding now
  reject incomplete credentials, including legacy records missing that keypair.
  Existing keyed struct literals remain supported; unkeyed literals must name
  their fields when using the expanded struct.

### Changed

- Starting a Computer never replaces one that is running or paused. Reconnect
  with `AdoptExisting`, stop it first, or use `RecoverComputer` after a recorded
  failure.
- Creating and starting a Computer are safe to retry: a retried request never
  creates a second Computer or changes its identity, and the call still returns
  only once the Computer is ready and its state restored.
- A stop already under way can be completed from another backend or a fresh
  SDK instance. No saved binding revision is required.
- `ListSkills` lists only the Pine skills your agent can be offered. Pine
  skills carry `switchable` in place of `class`, and `disabled_reason` is gone;
  `enabled` still says whether the next agent is offered the skill.
- `Capabilities` lists only the product features this Computer can use, each
  with `id`, `title` and `description`. The per-feature `state` and the
  learned-skill limits are gone.

### Removed

- The generic sandbox operations. Use the Computer methods (`CreateComputer`,
  `StartComputer`, `StopComputer`, `DeleteComputer`) instead.

### Fixed

- `Session.Exec` no longer reports a successful exit when a completion frame
  follows an error without an exit code. Truncated streams keep an unknown exit.
- `Client.AvailableLocations` with an unknown or revoked `pk_` says so
  (`invalid project client key`) and wraps `*InvalidClientKey`, the type
  project-token minting returns, so `errors.As(err, &invalidKey)` works. It is
  still a `*LocationDiscoveryError`.

## [0.3.14] — 2026-09-30

### The SDK at the start of the beta

- **Computers.** `Client.CreateComputer` provisions a persistent Computer, in a
  country you choose (`AttachOptions.Location`) or one picked for you, and
  `AttachComputer` or `AdoptExisting` reconnects it later from the identity and
  keys your backend keeps. `Computer.Stop` saves cookies, learned skills and
  localStorage and releases the runtime; `DeleteComputer` removes a Computer and
  its saved state for good.
- **Credentials.** Your backend holds the project `pk_` key and each
  Computer's keys. Private keys never leave it, so Pine can't read a
  Computer's saved state. The SDK mints the short-lived credentials each call
  needs; tokens are never method parameters.
- **Sessions.** Several sessions on one Computer, each with its own browser
  window, shell and work directory, sharing the Computer's sign-ins.
- **Pine's agent.** `Session.Agent()` runs a goal, then steers, answers,
  cancels or resets it; its events stream with typed constants and resume from
  a saved cursor. Secrets reach the agent by name (`$NAME`) and never enter the
  conversation.
- **Driving it yourself.** `Session.Drive()` observes the page and acts on it,
  with helpers such as `Click`, `TypeText` and `Scroll`, and manages tabs;
  `Session.Exec` runs shell commands.
- **Files and artifacts.** Read and write the work directory, and list, open or
  zip the agent's artifacts.
- **Skills.** `Session.Learn` and `Session.Teach` draft a skill from a finished
  turn or a person's demonstration for you to review. `ListSkills` lists the
  Computer's skills, and `SetSkillEnabled` switches Pine's optional skills on
  or off.
- **Passkeys.** List and remove a Computer's passkeys, and approve or decline
  new ones.
- **Your users at the desktop.** `Session.Delegate` mints a short-lived,
  view-only desktop envelope for the web SDK; `TakeControl` and
  `ReleaseControl` pass the controls.
- **Errors.** A flat set of errors you can match with `errors.Is` and
  `errors.As`, including project capacity (`ErrCapacityExceeded`), binding
  conflicts and a Computer whose runtime is gone.

### Earlier releases

- Versions before 0.3.14 were private previews. This release supersedes them.
