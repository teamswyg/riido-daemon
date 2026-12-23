# Agent task execution and bounded correction

[Policy and evidence manifest](agent-task-execution.riido.json) is the structured source for this reader.

RIID-5817 owns action-oriented instruction delivery, host-verified completion,
and bounded correction. The host remains the authority for repository paths,
verification commands, and whether a correction may run.

## Observed gaps and changes

Concrete implementation requests must lead to changes and validation, with an
explicit blocker when work cannot proceed. A planning-only response is not
completion. Pure questions and genuinely ambiguous requests keep their existing
clarification behavior. Final answers state outcome, changed files, verification,
and any remaining blocker in the user's language.

Codex receives Riido agent, execution, and telemetry instructions through native
developer instructions. Its user input starts with the requested task. The canonical
assignment title is display metadata for native `thread/name/set`, sent after
`turn/start` acknowledges the persisted thread. Unsupported naming emits a warning
and never fails task execution. Cursor
inlines a supplied system instruction because its CLI lacks a separate surface;
it must never silently discard that instruction. Native error flags, error
details, and error-limit result subtypes remain failures despite partial output.

Execution bindings may specify `continuation_limit` from 0 to 2 (default 0).
Only an otherwise completed run with missing/unchanged required files or a
failed host check may continue, and only with a native resumable session.
The continuation reuses the exact assignment, prepared repository, provider,
model, and permission envelope. It asks the provider to address the bounded
verification feedback and then verifies again. It never clones over changes,
reclaims the assignment, or repeats an acknowledged terminal report. Cancellation,
authentication, policy, provider failure, invalid output paths, and verification
timeouts do not trigger continuation. Exhaustion stays failed with its reason.
Corrections also retain the previous run’s selected native-resume executable and
capability fingerprint while preserving per-run CLI capability release and claim
ownership fencing.

Verification runs outside the supervisor mailbox so checks cannot hold unrelated
assignments or cancellation. Heartbeats retain supervisor-owned execution IDs
during preparation, verification, correction and pending terminal acknowledgement,
even when the native provider slot is free. Only an acknowledged completion
releases that ownership; a failed start report never acquires it. Daemon IPC
activity counts include those retained executions so desktop updates cannot treat
verification or an unacknowledged result as idle. Evidence is
persisted before the terminal report.

OpenClaw discovery uses bounded native `models list --json`, including CLI harness
routes absent from legacy config. Its selected model is passed to `agent exec
--model` so model selection is honored. Listing a model does not prove all routes
can infer; the configured native default has its own actual file-write gate.

## Open-source comparison

Reviewed upstream source on 2026-10-13; these are design references, not copied
implementations or evidence that upstream behavior is installed locally.

- [OpenHands stuck detector](https://github.com/OpenHands/software-agent-sdk/blob/7bd668c9ab74f62c85745cd95adb503f53e7228b/openhands-sdk/openhands/sdk/conversation/stuck_detector.py)
  bounds its observation window and detects repeated action/error and monologue
  patterns. Riido applies a bounded host-evidence correction limit, avoiding a
  text-only heuristic that could interrupt legitimate long-running tools.
- [SWE-agent action execution](https://github.com/SWE-agent/SWE-agent/blob/3ea751c087f32b16e039a2233dd6eefecef325d5/sweagent/agent/agents.py)
  distinguishes proposed actions, execution observations, and exit outcomes.
  Riido likewise separates provider completion from verified file/check evidence.
- [Codex app-server](https://github.com/openai/codex/blob/be5296d4672f59205c1b8a76f46e74eae4f10d51/codex-rs/app-server/README.md)
  supplies native thread resume and instruction surfaces. Riido preserves a native
  session instead of inventing a fresh conversation to repair verification.
- [OpenClaw agent exec](https://github.com/openclaw/openclaw/blob/b16b840223aed400b89dba0a13dd325eab0d74f7/docs/cli/agent.md)
  describes an isolated execution whose cwd is the tool workspace. The installed
  CLI's disposable-file gate must pass independently; this does not override
  Riido's currently conservative worktree capability declaration.

## Provider recovery open loop

The loop registry tracks `provider-recovery-evidence-intake` as open intake.
RIID-5822 owns recurring compatibility and failure-injection observations;
RIID-5823 owns recovery policy and provider-change handling. Promote automatic
recovery only after proving: transient failure classification; native session and
workspace continuity; cancellation and approval fencing; bounded attempts and
latency; no duplicate external effects; restart/outbox convergence. Login and
quota failures require operator action, not repeated calls or provider switching.
Never auto-update CLIs or restart active work merely because a health probe fails.

Terminal login failures carry `assignment_failure_category=provider_authentication`
on the existing assignment event surface. This classification leaves the run
failed and does not manufacture host verification, alter the selected workspace
or repository grant, or enable correction. Execution-context metadata continues
to carry only its existing bounded observations. Login guidance and a failed
result's newly allocated native ID cannot authorize replacement of established
history; a subsequent user retry remains subject to control-plane ownership and
the daemon's native-session binding checks.

## Verification scope

On the initial main baseline, real Claude, Codex, Cursor and OpenClaw disposable
file-write gates passed. This proves the selected local CLI/account environment,
not all versions, machines, accounts, approvals, or restart paths. Deterministic
regressions, cancellation/limit/concurrency race tests and fresh real instruction
probes passed after the changes. A real Codex two-turn native resume preserved
the same clone, wrote the expected file and passed the host check.
Record failed or skipped gates explicitly; unbound tasks still lack host semantic
verification and provider outage self-recovery is not claimed.

## Execution environment and status · RIID-5820

The contracts [Provider recovery design](https://github.com/teamswyg/riido-contracts/blob/main/docs/20-domain/provider-recovery.md) defines the target recovery hierarchy; RIID-5820 did not implement provider failover. The subsequent [RIID-5822/5823 runtime](provider-recovery.md) implements only explicitly authorized pre-dispatch handoff and finite known-not-started retry; blind replay remains prohibited. Host-only execution binding configuration owns exact workspace/task repository paths and verification argv. Atomic local updates affect subsequent executions; each preparation captures an immutable binding and resumed sessions retain their scope checks. Local IPC observations expose the actual execution directory to the host. SaaS receives only bounded workspace kind, verification status, diagnostic code and next action. Absolute paths, commands and credentials are not shared diagnostics. A provider-reported completion without a host check stays `not_configured`, not `passed`. Stop/cancel, timeout, preparation, native-session and verification failures carry distinct codes rather than inferred authentication failures.

Repository preparation (`git clone`, remote removal) and verification checks run with `childenv.Environ()` (RIID-5900): the daemon's device credential (`RIIDO_DEVICE_SECRET`, `RIIDO_SAAS_TOKEN`, `RIIDO_TOKEN`) is removed from every child environment, so a correction or resumed run cannot read it either.

원본 저장소만 선택한 binding은 검증 없이 clone에서 실행한다. changed_files와 checks는 둘 다 비우거나 둘 다 설정해야 한다. 폴더만 설정한 완료는 not_configured이며 호스트 검사 통과가 아니다.

Windows 로컬 IPC는 연결마다 새 named-pipe handle을 사용한다. 응답 후 CloseHandle만 수행해 client가 buffered response를 끝까지 읽게 하고, 재사용하지 않는 handle에 DisconnectNamedPipe를 먼저 호출해 unread data를 버리지 않는다. flush로 미읽기 client를 무한 대기하지 않는다. 근거: [DisconnectNamedPipe](https://learn.microsoft.com/en-us/windows/win32/api/namedpipeapi/nf-namedpipeapi-disconnectnamedpipe), [FILE_PIPE_CLOSING_STATE](https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-fscc/6b6c8b8b-c5ac-4fa5-9182-619459fce7c7).

## Local claim termination observation (RIID-5900)

Fresh device-authenticated `PollStart` owns a private, process-local scope. Repeated
polls of the same epoch retain that scope; recovered `PollActive` and restart do
not recreate missing coverage. Each provider `Process.Start` reserves admission
before it runs, including starts whose Submit reply is lost. The core's direct
child Wait observation completes that admission before publishing Result.
Preparation, host verification, and correction workers reserve work before launch
and release it before their completion notification. Only successful provider
starts contribute to `started_invocations`.

Terminal sealing rejects new work and freezes unknown when any observation or
worker is missing. Neither a later successful Session nor a late worker can
upgrade it. The supervisor carries the source binding and aggregate in private
context; public Result/event metadata cannot supply proof. Unknown observations
complete ordinary business processing without a new outbox.

The original claim binding freezes the terminal payload and event key. Until its
ACK is confirmed, retries send that exact terminal event. After a confirmed ACK,
only the device-authenticated termination receipt is retried, with the original
assignment and lease even if a new epoch is now running. Cleanup and text fallback
must not touch that new epoch. `needs_user_input` remains Running and sends no
receipt; its resumed Active scope can execute but stays uncovered. An older
control plane's exact receipt-route 404/405 is unsupported/unknown and does not
block an already acknowledged business terminal. Other transport/status/ACK
failures retain the existing retry. This observation proves neither remote
provider completion nor OS descendant termination, and grants no CLI permission.

## Codex runtime continuity (RIID-8997)

A compatible CLI update between executions is checked against the origin journal as specified by [native session history](agent-session-history.md#codex-cli-updates-riid-8997). The original native ID, ownership and cwd stay fixed. Current-runtime admission and live binary fencing still apply; this does not authorize replay or a fresh conversation.
