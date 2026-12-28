# Agent session and history management

Native history reporting fails explicitly when the assignment authority is
missing or the message cannot be encoded. Neither condition acknowledges an
import or permits the next turn to proceed as if history had been persisted.

RIID-5819 owns daemon-side native session continuity. The server remains the
source of the requested resume ID; the daemon never selects a most recent
session or starts another session as an automatic recovery policy.

## Durable workspace binding

For providers with native resume capability, the filesystem workdir adapter stores a metadata-only native session binding
before publishing the provider pin. It binds provider/session ID to the exact
workspace, logical task, agent, runtime capability fingerprint, repository grant
and host execution binding. The SaaS source copies its stable Agent ID into
the provider-neutral `controlplane.MetadataAgentID`; SaaS report-routing keys
remain separate. Prompts, replies, credentials and environment values
are not stored in this index. Existing run IR remains the execution history.
Resumed sessions and the repository preparation they reuse start from the scrubbed
child environment (RIID-5900), so the device credential never reaches a native session.

When an authorized Git checkout fails, the session binding records that the
provider started in an isolated directory. A reply can reopen that directory
after daemon restart. The workspace, task, agent, runtime and repository grant
must still match. A session originally started with a checkout still requires
its retained repository.

A known resumed session reuses its original working directory (and therefore its
native CLI project history/config home), while each new run keeps its own event,
output and verification artifacts. Host execution checks take a fresh baseline
of the retained clone; no clone/reset discards previous work. Repository grants, incompatible runtime changes, missing retained directories and conflicting pins block resume
with a diagnostic. There is no fallback to a fresh session for a known broken
binding. Operator archive cleanup remains authoritative: an expired directory
may be removed and the next resume then reports the missing history.

A native session can have only one supervisor-owned execution at a time, including
preparation and verification. After a terminal result and a sealed positive local
quiescence proof, terminal delivery no longer reserves the session or claim
capacity. Pending history and result reports retain their original identity and
continue retrying; releasing local occupancy does not acknowledge their delivery.
Active, unknown, uncovered, and pending local work remain reserved. Local proof
does not prove remote or descendant termination, and provider admission checks
still apply. Bindings survive daemon restart. Older sessions without an index retain the
legacy workspace selection, with an explicit warning that continuity could not
be verified. Existing nonempty assignment clones are reused only when resuming
and their repository grant is confirmed by a binding; an unindexed Git resume
is blocked rather than silently cloning a replacement. Adapters without the
optional persistence port retain their existing behavior.

## Native identity boundary

Before an event is published, all providers share the same guard: the requested
resume ID and the first nonempty provider pin are immutable. Blank/duplicate
pins are ignored. Claude/Cursor result-only IDs pass through the same guard,
so a missing initialization event does not drop identity or bypass validation. A conflicting pin terminates the run without exposing or
persisting the foreign ID; no later success overrides that failure. A resumed
run retains its expected ID even if the provider exits before identifying it.
A successful resume must confirm that identity; a success without a pin is
blocked as unverified continuity. This does not prove provider semantic understanding or implement session fork,
OpenClaw resume, UI navigation, provider login-account identity isolation, or
provider automatic recovery. Capability fingerprints describe the executable
and execution policy, not the provider login account.

Claude may attach a newly allocated session ID to a result rejected at login.
That failed result is not a native history confirmation: do not publish or
persist its ID. Keep actionable login guidance in the output while preserving
the native failure reason supplied in `error` or `errors`. A resumed
run retains the server-requested ID; authentication never authorizes replacing
it. Successful result-only IDs still require the ordinary immutable identity
guard. The control plane owns any authorized same-conversation retry after an
initial login failure; the daemon does not replay work or select a new session.
Separate authentication-result, session-retry and terminal-report regressions
cover this boundary without weakening the existing ownership assertions.

A Codex wait correlated to the owned turn can receive idle-watchdog activity
from its named delegated threads. The session consumes the activity before
publication. The owned turn remains the source of assistant output and completion.

A current-session foreground Claude Bash call with an explicit finite timeout may
wait silently within that bounded tool deadline. It does not prove external
deployment progress or permit a retry. Tool termination revokes the allowance;
foreign sessions, background calls, duplicate starts and missing timeouts cannot
extend it. The [session lifecycle contract](../20-domain/provider-runtime/adapter-draft-fields/session-lifecycle.md)
owns the bounds. `silent_tool_session_test.go` covers cancellation, hard timeout,
expiry and completion; `native_silent_wait_test.go` compares the prior timeout
with successful same-process waiting using the real CLI and a harmless fixture.

Claude can complete an internal background notification before processing the
queued user request on resume. Such notification results cannot pin or finish
the user execution. The process continues with its original request and workspace;
its eventual user result still passes the immutable identity guard. The
[session lifecycle contract](../20-domain/provider-runtime/adapter-draft-fields/session-lifecycle.md)
owns this result classification. `notification_result_test.go` covers continued
execution and bounded idle waits; `native_notification_test.go` reproduces the
same-session continuation with a synthetic history and local API on Claude 2.1.345.

## RIID-6142: Codex MCP tool confirmation

Only an MCP tool confirmation for the pinned thread and acknowledged turn can
enter the existing human approval flow. Supported requests are marked by Codex
as MCP tool calls and use an empty confirmation form. The approval shows the
request's question, without publishing form metadata or tool arguments.
Approval is per request and cannot be granted by the automatic tool policy.
Return the matching JSON-RPC ID with Codex's `accept`, `decline`, or `cancel`
action. Unsupported forms and uncorrelated requests are cancelled explicitly.
Cancellation and existing hard and idle deadlines continue to bound the wait.

### RIID-8811: Deny one MCP tool without cancelling the owned turn

A supported native MCP confirmation advertises `ContinueAfterRejection` because
its correlated `decline` response rejects that tool while leaving Codex able to
finish the remaining work. After successfully writing that rejection, resume the
same running session and publish the rejection reason. Resolver errors and missing
resolvers also deny the tool; errors retain their original cause instead of being
reported as unavailable human approval. None of these paths grants permission.
Cancellation, provider exit and hard-timeout decisions still take precedence.
Unknown adapters, rejection build/write failures and ordinary policy-blocked tools
retain terminal blocking. Screenshots are optional in the quality workflow: an
agent must skip an attachment requiring new access instead of requesting access
and waiting before finishing the task and saving its body. Native rejection
continuation does not bypass or remove a pending approval wait.

## Evidence

Hermetic tests cover two follow-ups across adapter reconstruction, retained
files/native configuration with separate run artifacts, owner/runtime/grant
isolation, missing/corrupt bindings, fresh host verification baselines, and
native identity drift before publication. No model calls are required.

승인·답변 대기 통합 시에도 native session identity 검사를 먼저 수행한다. 자동 승인 정책은 한 번만 평가하며, 외부 세션으로 바뀐 출력이나 승인 요청은 게시하지 않는다.

요청 식별자 메타데이터를 추가해도 기존 Agent 소유권, 작업 제목, 서버가 지정한 native resume ID를 유지한다.

RIID-5820: 실행 시작 시 선택한 로컬 binding을 한 번만 캡처한다. 이후 폴더·검사 설정 변경은 다음 실행에 적용하며 진행 중 clone/native session의 권한과 cwd는 바꾸지 않는다. 변경된 binding으로 기존 세션을 이어가려 하면 기존 grant 검사를 유지한다.


Locally retained claims wait for the original lease-scoped Ready acknowledgement before preparation or provider admission. This pending state is not resumable execution evidence: a fresh daemon still skips active assignments without a durable native session. Cancellation, stop and runtime drift invalidate that local claim, and an activation from its old context cannot alter a replacement with the same execution ID.

RIID-8920: an authenticated `PollActive` response for an already `Running`
assignment with a durable native session is the existing read-only resume
admission. Capture that provenance privately on its local claim, and require
the same current scope, assignment, lease, runtime and native session before
preparation. Do not replay first-start Ready, synthesize Running, or poll again
to admit this recovery: those actions respectively reject a valid running
resume, clear a pending answer, or risk claiming another queued assignment.
Fresh `PollStart` (including a previous session), active Leased/Ready claims,
and a saved Running snapshot without that provenance still require Ready.
Cancellation, server-terminal evidence and identity drift reject recovery;
resuming does not recreate coverage for provider processes from before restart.

Cancellation watches preserve the original claim context across asynchronous delivery. They directly cancel only that captured context. The supervisor checks that the same claim still owns an execution ID before routing provider cancellation. A delayed cancellation from an old claim cannot stop or mutate a replacement sharing that ID; current-claim cancellation still interrupts preparation and running sessions. Hermetic obsolete-watch and pending-preparation regressions cover this boundary.

The watch records the control-plane reason in the captured context before publishing its mailbox message. A provider or activation that observes cancellation before that message is processed can use the original reason.

## Response timing boundary · RIID-5821

The claim-to-terminal metric starts at the accepted claim and includes preparation,
verification and delivery. Adapter elapsed time may include event backpressure;
it is not native inference time. Multiple explicit continuation results are counted
and do not appear as one native turn. Timing summaries contain no session/task
identifiers and never change native pin ownership, cwd/grant binding, resume
selection or terminal acknowledgement identity. Native-session continuity and fresh
host-verification regressions remain required alongside timing tests.

## RIID-5891: Import visible native history on Riido continuation

RIID-5891 imports Codex/Claude text when the next Riido request resumes the exact
bound session. Session/workdir/runtime ownership remains governed by
this document; this does not scan other projects or start watchers.

The consumer/wire contract is owned by Control Plane in
`docs/20-domain/ai-agent-client-api.riido.json` (`native-history-*` rules). Producer payload:
`agentbridge.NativeHistoryMessage`, sent as `riido_log` metadata
`native_history_message` with the assignment lease token. User/Agent text alone
is eligible. Tool output, reasoning and subagent sidechains are excluded.
The canonical task prompt anchors the history, and Riido prompt/response pairs
are skipped because the server already projects them. Stable provider IDs allow
the consumer to deduplicate replays. Identical text is not a deduplication key.

Codex reads inline resumed turns or all `thread/turns/list` pages (`asc`, `full`)
before `turn/start`. Claude opens only the exact session JSONL in its bound
project directory before process start, checks file stability, follows the main
parent chain and publishes only after the provider confirms the session ID.
Native history messages are guarded again by the session actor and retained by
the supervisor when reporting fails. Pending imports gate terminal delivery.

Unreadable/compacted/incomplete or foreign history fails explicitly. Text limits:
64 KiB/message, 2,000 imported messages, 4 MiB text; transcript limit 64 MiB and
Codex turn limit 10,000. Attachments are not uploaded. Concurrent external turns
must finish before a Riido continuation. No fallback to a latest/new session.

Deploy the Control Plane consumer before this producer. Roll back producer first.
An owned Codex run recognizes `contextCompaction` item start and completion
for its pinned thread and acknowledged turn. If an identified compaction is
still active at the semantic idle deadline, the session loop can grant one more
configured idle interval per silent interval. This allowance is shared with
the running-turn recovery below and is rearmed only by the verified output
progress described there. Compaction start/completion alone cannot rearm it. This applies to provider output processing only. Tool
approval waits, cancellation and the hard deadline retain their existing limits.

An owned Codex run checks its pinned thread and acknowledged turn when semantic
idle expires. The read-only request has a two-second budget and runs through the
ordinary session actor. Progress, approvals, cancellation, process exit and
terminal notifications continue through their existing handlers while the read
is pending. Matching terminal notifications can finish the run before the read
reply, with the final answer in the terminal payload or a preceding item.
Missing, foreign and stale notification identities cannot finish the run.
A matching completed turn with a completion timestamp and an answer
can recover the result. A matching `inProgress` turn can receive one additional
configured idle interval per silent interval, shared with the compaction allowance.
Only new nonempty assistant text or command output for the pinned thread,
acknowledged turn and a nonempty item ID rearms the shared allowance. Rearming
also invalidates the previous running-turn confirmation, so the next allowance
requires a fresh matching read or currently active identified compaction. Status
alone, empty output, already streamed completion text, logs, usage updates and
foreign or stale notifications cannot renew this allowance. Missing, foreign, stale or failed reads do
not extend the wait. Actual semantic progress ends the read and restores the
ordinary watchdog; late read responses cannot affect the run. Cancellation and
the hard deadline retain priority. No recovery starts a new turn or repeats a
tool call, and the original execution claim still owns result publication.

RIID-6203 regression evidence: `owned_idle_continuation_test.go` reproduces a
still-running turn killed at the first idle deadline and a completion lost while
reading. The same suite covers bounded continuation, identity rejection and the
ordinary event path during recovery. The initiating network outage in RAX-52
remains unproven; these tests establish the daemon's premature termination and
event-loss defects without claiming to reproduce that external outage.
Owned `item/commandExecution/outputDelta` notifications with a nonempty item ID
and delta count as semantic activity after thread/turn correlation. Raw command
output is not published as assistant text or completion. Missing or foreign
identities and empty output cannot keep the watchdog alive.

Existing first runs and unrelated providers do not read local history. This is
append-only projection, not a realtime mirror or source edit/delete replication.

Primary protocol references:
- https://learn.chatgpt.com/docs/app-server
- https://code.claude.com/docs/en/agent-sdk/sessions
- https://github.com/anthropics/claude-agent-sdk-python/blob/main/src/claude_agent_sdk/_internal/sessions.py

Verification uses synthetic `native_history_test.go` fixtures for both providers,
the shared selection tests and the session/supervisor delivery regression suites.

A resumed provider session reopens its retained workdir. Pull request checkout
and task-branch recovery run only during workspace preparation for a fresh
provider session, so a linked PR cannot replace a resumed session's files.

## Codex CLI updates (RIID-8997)

Between executions, a newer stable same-major Codex can resume the original native ID and cwd when the bound origin journal proves the same runtime, policy bundle, adapter and protocol contract. The binding stays immutable; each run uses the current capability fingerprint for admission and drift fencing. Missing evidence fails closed. The [provider-session contract](../20-domain/provider-runtime/runtime-actor-boundary/provider-session-preservation.md) owns the exact comparison and rollback rules.
