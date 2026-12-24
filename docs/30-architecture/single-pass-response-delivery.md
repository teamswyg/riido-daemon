# Single-pass response delivery

This change retains one provider turn on the normal path. There is no classifier,
reviewer, summarizer or automatic quality-retry model call. Existing explicitly
configured verification continuations and provider recovery are unchanged.

## Contract

- Answer-only requests need no repository, file mutation or shell check.
- The latest user request controls scope; historical task instructions are context.
- Requested execution must be reported with observed evidence, not proposed steps.
- A provider success with no non-whitespace answer and no verified host result is
  a failed empty response, never a generic successful completion.
- Terminal acknowledgements use a deterministic key scoped to execution, lease
  and result, including retries beyond the HTTP retry budget.
- Empty history entries do not consume the recent-message budget.
- Buffer streamed text before network state updates. Failed delivery must not erase
  the only answer; final delivery can recover the accumulated text.
- Measure daemon claim-to-first-text, first delivery and terminal acknowledgement
  with its own clock. Measure server event handling and assignment age with the
  server clock. Do not subtract clocks across machines or call these UI paint time.
- Logs contain identifiers, status and timing only, never prompts, tokens or answers.

## Active-run scheduling

Long-poll only while there are no in-flight runs and no queued supervisor
messages. Preparing, running and pending terminal delivery all count as in-flight.
A claim earlier in the same runtime wave disables long-poll for later runtimes.
Otherwise a provider that has already buffered its events can lose the cancellation
wakeup and each timer tick can delay another event by an entire poll timeout.
Short polls remain enabled so other providers can accept work during a run.

## Verification and boundaries

Focused regressions cover normal single-turn answers, text-only completion,
whitespace/empty completion, failed first delivery and terminal fallback, scoped
history and the latest directive. Local authenticated Codex runs measure first SSE
answer and terminal state before/after with the same prompt and runtime-default model configuration. They are
small observations, not a statistical speedup claim. Test timing overhead separately
with local benchmarks; no model calls occur in ordinary unit tests.

No frontend, dependency, deployment, container isolation or new worktree lifecycle
is introduced. Existing session recovery and opt-in host checks remain authoritative.

## Local measurements — 2026-10-16

Answer-only task: summarize the supplied note in two Korean sentences, with no
repository, tools or file creation. macOS arm64 / Apple M3 Pro, Go 1.26.5,
Codex CLI 0.161.0, same runtime-default model configuration (resolved model ID
not pinned). Baselines: daemon `96304799a998791e2485d974a4a774c9166743cb`,
control-plane `82787a78f678300ce7dc9faafde4bca190ba56b9`.
Each run used disposable local server state, a separate local test account/device,
and the existing user's authenticated Codex CLI. No production state was used.

| Run | Before first SSE (ms) | After first SSE (ms) | Before terminal observed (ms) | After terminal observed (ms) |
| --- | ---: | ---: | ---: | ---: |
| 1 | 6324 | 7139 | 7051 | 8281 |
| 2 | 6751 | 12265 | 7255 | 12767 |
| 3 | 6824 | 6857 | 7300 | 7459 |
| 4 | 7494 | 7347 | 8138 | 8075 |
| 5 | 6275 | 6253 | 7064 | 6923 |
| Median | 6751 | 7139 | 7255 | 8075 |

Observed medians increased by 388 ms (5.7%) and 820 ms (11.3%). This is **not a
speedup or no-regression claim**: five unrandomized runs per revision, variable
provider latency and workstation load, one 12.265 s first-answer outlier, and no
pinned model ID. Runs 1–4 exercised the same answer path before the final terminal
retry-key/history-empty-row hardening; run 5 used the final functional code.
Provider/internal API request counts are not measured by session counts.

After runs recorded first-text-to-server-ack delays of 22, 9, 10, 16 and 11 ms.
For the outlier, claim-to-first-text was 11295 ms, then first delivery took 9 ms;
the delay occurred before answer text reached the daemon, not in its subsequent
HTTP delivery. This does not identify a particular upstream cause.
Timers start immediately before assignment POST after server/daemon readiness
and SSE connection. They include assignment scheduling; they exclude initial
service startup. Terminal observation polls every 100 ms. Baseline runs 1–3
used 10 ms SSE timestamp resolution. SSE receipt is not desktop UI paint time.
All ten runs produced streamed and final Korean answers; no manual desktop UI
validation is claimed here.

The opt-in native integration probe counted **one `turn/start` and one process
start**, with provider elapsed time 5272 ms. It checks no host verification was
required. This verifies the ordinary daemon turn path, not provider-internal
inference requests. Existing explicitly enabled continuations/recovery can still
start additional turns; this change adds none.

Prompt-construction microbenchmark (three samples, same 4800-character context):
72901/82149/93555 ns/op before, 20101/19714/17469 ns/op after; approximately
47176 B/op and 20 allocs/op in both. Both are below 0.1 ms in these samples;
these are prompt-building costs only, not model or end-to-end latency.

## Reproduce locally

Clone both PR branches into sibling `riido-daemon` and `riido-control-plane`
directories. From riido-daemon:

```sh
# riido-daemon
 go build -o /tmp/riido-response-daemon ./cmd/riido
```

Build `/tmp/riido-response-server` using the [control-plane build and verification instructions](https://github.com/teamswyg/riido-control-plane/blob/1d8280d816c6b10713d281b3ef2466d0e13a8672/docs/30-architecture/single-pass-response-delivery.md#reproduce-locally). Then, from riido-daemon:

```sh
python3 scripts/measure-single-pass-response.py \
  --daemon /tmp/riido-response-daemon \
  --server /tmp/riido-response-server
AGENTBRIDGE_INTEGRATION=1 go test ./internal/agentbridge/supervisor \
  -run '^TestIntegrationAnswerOnlyUsesOneProviderTurn$' -v -count=1
```

Requires a locally installed and authenticated Codex CLI; these two commands
consume actual provider usage. To pin a supported model, pass `--model MODEL_ID`
and set `AGENTBRIDGE_CODEX_MODEL=MODEL_ID` for the native test. The script prints
its measurements and private temporary evidence path and stops its own processes.
Do not commit the retained state: it includes disposable device credentials and
local run content. Existing desktop login/profile is not needed for this probe.

Ordinary validation (does not opt into real provider calls):

```sh
go test ./...
golangci-lint run ./... --timeout=5m
# riido-daemon
 go test -race ./internal/agentbridge/controlplane/saasplane ./internal/agentbridge/supervisor
```

Both full Go suites and the listed race checks passed. Lint is recorded in the PR.
Raw local logs are intentionally excluded; sanitized measurement values are kept
in the companion executable manifest.

## Loading regression — 2026-10-16

A local staging session showed provider event processing separated by repeated
25-second pauses while another runtime had no work. Pending events had already
cancelled an earlier claim, so a subsequent idle long-poll could still block the
single supervisor mailbox. Restrict long-poll to completely idle claim waves.

The deterministic active-run/queued-message probe exhausted its 200 ms deadline
before the change; afterwards the two claim waves took 38/17 microseconds in one
local observation. These values measure scheduling only, not model speed.
The original task page was verified with a one-line Claude answer after installing
an explicitly labelled local daemon build. Claim-to-first-text was 14425 ms,
first delivery acknowledgement 14844 ms, and terminal acknowledgement 18145 ms.
The answer and stopped loading indicator were verified in the browser. Initial
idle assignment discovery and provider time remain outside the fixed queue stall.

The client separately bounds an open-but-silent task SSE connection to 30 seconds,
then re-reads state and reconnects. This recovers missed terminal events; it neither
retries the task nor calls the model. This daemon change adds no model calls.

## Bounded delivery backlog coalescing

When the supervisor has queued consecutive plain text deltas or diagnostic log
lines from one execution, combine their network report. Do not wait for a timer
or for another event: an isolated first token is delivered immediately. Bound
each group to 64 events and 64 KiB. Keep original provider events in the local
journal. Never merge across executions, event kinds, structured metadata,
approval/recovery/lifecycle boundaries or terminal results. Preserve the order
of every non-coalesced event and the final result. Existing failed-delivery text
retention and terminal retries remain authoritative. This reduces serial HTTP
round trips under network backpressure without adding model calls or changing
the control-plane event contract.

## Delivery measurements — 2026-10-17

An actual development-app run finished its Codex turn in 13.089 seconds, but
reported daemon completion 57.647 seconds later. The supervisor was synchronously
reporting diagnostic lines and tiny text deltas as separate HTTP round trips.

A deterministic queued-event test (20 logs, 44 text fragments, 5 ms per report)
failed before the change with 64 reports / 361 ms; after grouping it used 3 reports
/ 17 ms. Original text, journal records, execution boundaries, structured events,
approval state and terminal ordering are covered. An isolated first token does
not wait for a timer. Codex JSON parsing plus text-event translation measured
1710–1736 ns per representative delta (3 benchmark samples), far below the observed
network backlog. This microbenchmark does not measure all possible large frames.

The live comparison used daemon baseline `3349ddc`, control-plane base `70dd668`
with timing instrumentation, Codex CLI 0.161.0, and the same two-sentence Korean
summary request. A loopback proxy added **200 ms to each event acknowledgement**
to reproduce network backpressure. The client SSE connection bypassed this proxy.

| Metric | Before | After |
| --- | ---: | ---: |
| Request to first SSE answer | 10.388 s | 8.098 s |
| Request to terminal state (100 ms polling) | 19.924 s | 9.729 s |
| Provider turn | 5.918 s | 6.959 s |
| Provider completion to daemon completion | 11.740 s | 0.577 s |
| Event HTTP requests | 87 | 25 |
| Partial SSE snapshots | 37 | 2 |

Local server partial/terminal processing medians were 12.5 / 14 ms, including
assignment commit medians 5.5 / 6 ms and client projection medians 6 / 7 ms.
One run per revision, variable model output/startup and runtime-default model:
these are observations, not a production speedup guarantee. There was one native
session per run and no additional model-call stage. SSE receipt is not UI paint
time. The separate client silent-stream recovery PR remains a distinct concern.

Reproduce with the existing script plus `--event-delay-ms 200`; the default is
zero (no proxy). Run the same current script with the before and after daemon
binaries and the same server. The proxy records event type/count and upstream
duration only, and is loopback-only. Provider turn timings above were extracted
from the exact local Codex session IDs pinned by these two disposable runs; no
prompts, answers or credentials are included in the measurements.


## Cancellation and deferred terminal delivery

A cancellation observed for the matching claim before its first terminal report
is attempted takes precedence over a queued provider completion, with or without
host verification. Do not infer an external stop from the task context alone:
finishing a task also cancels that context internally. An old claim cancellation
must neither change a replacement claim's result nor supersede its notifications.

After an explicit claim cancellation or a Cancelled result, obsolete Running,
tool-running, waiting-for-input and approval notifications no longer precede the
Cancelled terminal report. Keep their existing local provider journal records and
append a bounded local supersession diagnostic. Session ownership and other
non-superseded delivery records keep their existing retry order. No generic
HTTP400 is treated as success and server transition/lease fences remain intact.

ToolCallStarted also maps to assignment_running, so suppress late tool starts
after claim cancellation is known and retain bounded local supersession evidence.
Each late start would otherwise produce a new report; tool starts are not retained
for supervisor retry. Active claims still report starts, while session pins and
tool completion/failure records remain deliverable after cancellation.

A buffered result that has not reached the reporter can still be cancelled; append
a cancellation correction and update its keep-in-place archive without erasing
the earlier provider completion evidence or usage.

Once a terminal report has been attempted, keep that outcome immutable
across ambiguous HTTP failures, late cancellation and shutdown. Retry the same
terminal event key so a committed outcome whose acknowledgement was lost can be
recognized. This change does not add an authoritative assignment readback API or
claim to reconcile every stop occurring after an unacknowledged terminal attempt;
that broader race remains separate work. It adds no provider or model calls.


## Phase metrics and matched latency diagnosis · RIID-5821

Emit one bounded JSON `agent_execution_timing` summary after a successful terminal
ACK. Include completed/failed/cancelled/timeout/aborted/blocked outcomes separately;
a fast failure is not a fast successful answer. Unknown or inverted durations
are -1. Do not log task/session/account identifiers, answers, errors, model prompts
or local paths. Provider/status/version labels are allowlisted.

Capture the first nonblank text at runtime forwarding before the supervisor
mailbox, preserving per-fragment timestamps and original Unicode character/event
counts across batching. This is not necessarily the provider's first native token.
Label the adapter clock explicitly as including possible backpressure; native
turn time remains -1 when not independently observed. Unobserved queue/report
durations are also -1. Capture adapter Result.StartedAt/FinishedAt before optional host verification;
multiple explicit continuation results are counted separately and their combined
provider duration remains unknown rather than pretending they were one model turn.
This adapter lifetime is not pure inference time. Record the maximum observed
mailbox wait and total reporter-call time/attempts/failures including retries.
Keep terminal outcome/ACK identity, event ordering and original journal unchanged.
A terminal that never receives an ACK does not produce a successful summary; its
absence must not be counted as zero latency or zero failures.

Metrics are monotonic process-local intervals. `claim_to_terminal_ms` includes
preparation, model/tool execution, host verification and delivery.
`post_provider_ms` includes journal/queue/verification/retries after the original
adapter result. A version alone does not prove model/configuration equality.
The user-supplied v92/v93 observations (780267→96780 ms total;
615593→2762 ms after provider; provider 163330→92285 ms) are historical single
samples without reproduced artifacts here. No fixed completion-time target is
set. These intervals alone neither establish optimal latency nor isolate native
model time; adapter event backpressure can delay terminal processing.

Use fixed answer-only tasks and pinned provider/model/configuration, at least
20 samples plus failures/cancellations and independent answer/host checks before
comparing native and daemon paths with matching task/context/session/reasoning
settings. Preserve longer work/approval behavior and recovery fences.
Do not change the user's model, remove task context or replay uncertain work to
force a shorter duration. Ordinary CI uses synthetic integrations, never real model calls.
The owning cross-repository metric and trust contract is
[agent-response-metrics](https://github.com/teamswyg/riido-contracts/blob/main/docs/20-domain/agent-response-metrics.md).

Local summaries can be allowlist-extracted and archived by the bounded operator
analysis tool in riido-infra; the daemon does not gain direct public S3 access or
automatically upload prompts/logs. Anonymous incident metadata remains untrusted,
separate from CloudWatch observations and local synthetic tests.

The controlled-clock `TestAdapterElapsedIncludesBlockedEventDelivery` reproduces
consumer wait in the adapter interval with no model call. Terminal metric tests
cover ACK failure/retry, one summary only after ACK, and explicit multiple-result
continuations; they do not infer native inference speed.

## Completion independent of progress delivery · RIID-6237

The supervisor owns local ingestion and execution completion; a per-claim worker
owns best-effort remote progress. Plain commentary, diagnostic logs, answer
deltas and structured tool activity must not block provider event consumption on HTTP. Send the first display immediately, then combine compatible plain fragments at most
ten times per second. Completion cancels this wait. Actor groups remain bounded
by 64 events / 64 KiB; remote display groups remain bounded by 64 KiB. Bound
pending remote progress to 64 groups / 256 KiB; under congestion supersede the
oldest intermediate display groups. Keep original events in the local journal and
the complete answer in the session reducer's authoritative result. Never infer
completion from partial text, or execute another provider turn to repair delivery.

Tool start/completion/failure and repeated running/tool-running notifications use
this same lane (RIID-9533). Tool identities, arguments and original local journal
records remain distinct; structured events are never concatenated. Arguments
also count toward the queue byte budget. Initial execution binding is critical.

Offline regressions block a structured tool report while the provider completes,
times out or receives cancellation. Each terminal outcome must still reach the
reporter. Recovery circuit contention is validated in the same source revision;
see [bounded recovery](provider-recovery.md) for its independent attempt and
elapsed-time limits. No provider invocation is needed for these regressions.

Before an authority-bearing state boundary, cancellation, verification or terminal result,
cancel the in-flight progress request and retire pending display groups. HTTP
reporters must respect context cancellation. CompleteTask carries the original
complete output and retains its existing immutable idempotent ACK retry behavior.
Approval, native history, recovery and session ownership stay on the ordered
critical reporting path; their authority and retries are not weakened. No API,
credential, hard-timeout limit, or native parent/turn ownership changes are needed.

Checks: a real session/supervisor chain with 700 fragments and a blocked progress
report, and the same chain with blocked structured tool activity, must deliver the exact completed result within 1 second, without releasing
the blocked transport. A separate 750 ms hard-timeout/cancellation probe must
still terminate genuinely unfinished work. Queue tests cover bounded memory, text grouping, isolation and
cancellation. Existing approval/cancellation/terminal retry and race tests remain
required. The one-second criterion assumes a responsive terminal endpoint; a
server outage remains a delivery failure with retained terminal state, not a
successful zero-latency result. Version rollback restores the previous binary;
there is no data migration. CI and release/CDN verification precede production
completion reporting.
