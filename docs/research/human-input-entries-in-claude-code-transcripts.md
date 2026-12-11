# Human-input entries in Claude Code transcripts

Status: Research (input to the Work log Spec, mc-tvqak)
Date: 2026-12-09
Bead: mc-tvqak.3

## Purpose

Active spans are cut on gaps between the human's own message timestamps (Chart
"Work log of human HITL activity, recorded in the Bead Graph", Notes). The rule
that picks those messages out of a Claude Code transcript has to be exact. It
counts typed prompts and the human's answers to AskUserQuestion and permission
dialogs. It leaves out the launch prompt, tool results, hook-injected text and
other user-role lines that a machine wrote. This doc works out that rule field
by field from real transcripts, gives an example line for each shape, and lists
what `apps/mugicrew/claudecode/items.go` has to change.

## 1. Sources and method

- **Format owner.** Claude Code does not document its transcript JSONL. The
  parser says so itself: "The format is undocumented"
  (`apps/mugicrew/claudecode/items.go:29-30`). The installed Claude Code is a
  single binary with no bundled docs or changelog (`claude --version` →
  `2.1.341 (Claude Code)`; `~/.local/share/claude/versions/` holds only the
  binaries `2.1.337`, `2.1.339`, `2.1.340`, `2.1.341`). So the primary source
  for every claim below is the transcripts themselves.
- **Corpus.** All 1,388 `*.jsonl` files under `~/.claude/projects` (964 MB, 774
  project dirs). They hold 29,142 `type:"user"` lines, written by Claude Code
  2.1.318 to 2.1.341.
- **Scripts.** These were throwaway Python scripts run with `python3 -I` over
  the corpus. Each one counts the `type:"user"` and `type:"attachment"` lines,
  grouped by content form (string or block array, and the block types), the
  flags `isMeta`, `isCompactSummary` and `isSidechain`, and the fields `origin`,
  `promptSource`, `turnOrigin`, `rowSource`, `permissionDecision`,
  `toolDenialKind`, `toolUseResult` and `sentAtMs`. It also counts
  `queue-operation` records. All counts below come from that output.
- **How mugicrew launches a HITL session.** It runs
  `claude "<prompt>" --session-id <uuid> …` with the prompt as a positional
  argument (`apps/mugicrew/claudecode/claudecode.go:200-218`). AFK sessions run
  `claude -p … --output-format json` (`claudecode.go:50-64`).

## 2. The marker fields Claude Code writes on user-role lines

Since about 2.1.318, a user line that starts a turn carries three fields that
name who wrote it:

| `promptSource` | `turnOrigin` | `origin.kind` | count | who |
|---|---|---|---|---|
| `typed` | `human` | `human` | 945 | human typed it at the prompt |
| `suggestion_accepted` | `human` | `human` | 172 | human accepted a prompt suggestion |
| `queued` | `human` | `human` | 7 | human typed it while Claude was busy; delivered later |
| *(absent)* | `human` | `human` | 19 | human ran a slash command (`<command-message>` body: `/loop`, `/teach`, `/handoff`) |
| `sdk` | `sdk` | *(absent)* | 1,002 | `claude -p` prompt (AFK), `entrypoint:"sdk-cli"` |
| `system` | `task_notification` | `task-notification` | 250 | background task finished, `<task-notification>` body |
| `system`/*(absent)* | `scheduled` | *(absent)* | 44 | `/loop` / ScheduleWakeup firing (`wakeupSource:"loop_wakeup"`, `isMeta:true` on plain-text ones) |
| `system` | `peer` | `peer` | 8 | subagent hand-back or another session's message (`isMeta:true`) |

These counts come from the corpus survey; see §1 for the method.
`origin.kind == "human"` appears on exactly the lines where `turnOrigin` is
`"human"` and `promptSource` is `typed`, `suggestion_accepted` or `queued`, plus
the slash-command lines. Nothing machine-written carries it in the corpus.

Every other machine-written user line is marked in one of these ways:

- **`isMeta: true`** (159 lines) marks skill bodies (block array,
  `turnCompanion:true`, `sourceToolUseID`), `<local-command-caveat>`,
  `<system-reminder>`, `/loop` wakeups and peer messages.
- **`isCompactSummary: true`** together with `isVisibleInTranscriptOnly: true`
  (2 lines) marks the compaction summary. It is a **plain string that does not
  start with `<`**:
  `{"type":"user","message":{"role":"user","content":"This session is being continued from a previous conversation…"},"isVisibleInTranscriptOnly":true,"isCompactSummary":true,"timestamp":"2026-11-30T08:09:43.079Z",…}`
- **`rowSource: "harness"`** marks harness-written rows such as the interrupt
  marker (§6).
- **Hook output is not a user line.** SessionStart and UserPromptSubmit hook
  output is a `type:"attachment"` line (`attachment.type` `hook_success` 1,044 /
  `hook_additional_context` 1,044, `renderedRole:"system"`). The same holds for
  environment, instructions, skill listings, date, reminders and similar
  (`attachment` 29,999 lines in total). `items.go` ignores every `attachment`
  line (`items.go:72`), so hook-injected text never reaches it. The `<` prefix
  heuristic isn't needed for hooks.
- **Tool results** are `type:"user"` lines whose content is a `tool_result`
  block array. They carry `toolUseResult`, `sourceToolAssistantUUID` and, from
  about 2.1.330, `permissionDecision` (25,985 lines).

Only two plain-string user lines that don't start with `<` and aren't meta lack
`promptSource`, and both are the compaction summaries above. Every other one
carries a `promptSource`.

## 3. The launch prompt

The positional HITL launch prompt is recorded **exactly like a typed prompt**.
Here is the first user line of a HITL crewmate session:

```json
{"type":"user","message":{"role":"user","content":"You are a mugicrew crewmate: one agent session working one b…"},"timestamp":"2026-11-18T03:18:46.460Z","permissionMode":"auto","origin":{"kind":"human"},"promptSource":"typed","turnOrigin":"human","turnPosition":{"promptIndex":1,"turnIndex":1},"entrypoint":"cli","version":"2.1.327"}
```

The survey took the first plain-string human-looking line of every interactive
(`entrypoint:"cli"`) session. In all 262 sessions whose first prompt is a
mugicrew crewmate prompt, from 2.1.318 to 2.1.341, it reads
`promptSource:"typed", turnOrigin:"human"`. No field tells it apart from a
prompt the human typed. Even `turnPosition.promptIndex` is `1`, as it would be
for a first typed prompt. The AFK (`-p`) launch prompt does look different:
`promptSource:"sdk", turnOrigin:"sdk"`, no `origin`, `entrypoint:"sdk-cli"`.

**Finding:** only position can exclude a HITL launch prompt. It is the first
`origin.kind=="human"` user line of the session. `items.go` already does this
with `sawPrompt` (`items.go:91-94`). `sawPrompt` lives on the `ItemParser` and
is not reset when a `Tail` crosses a `continued-in` handoff (`items.go:171-173`
resets only `partial` and `cost`). The `uuid` dedupe drops the repeated launch
line in the destination (`items.go:75-83`), so the destination's genuinely new
human lines stay `human`.

## 4. A typed message with an attachment or image

- **Image.** The corpus has **no** user line whose content is a non-tool-result
  block array (zero lines from the content-form tally). Every `"type":"image"`
  block or `[Image` string sits inside a `tool_result` (a Read of an image
  file). So no primary source available here shows how a pasted image is
  recorded. Rule A in §8 keys on `origin`, not on content form. It therefore
  classes a block-array human message correctly whatever its blocks are, and
  the text body is the first `text` block. See Open questions.
- **@-mention or file attachment.** The typed prompt stays a plain-string user
  line with its normal `promptSource:"typed"`. The mentioned file follows as a
  separate `type:"attachment"` line, for example `attachment.type`
  `at_mention_reference` (3), `file` (5) or `directory` (12), with
  `renderedRole` `"system"` or `"user"`. A `/skill` mention in prose adds a
  `skill_mention` attachment (7). These attachments are not the human's message
  and don't need counting. The prompt line already carries the timestamp.

## 5. AskUserQuestion answers and permission-dialog decisions

The human's decision rides on the `tool_result` user line, in
`permissionDecision.source`. It is never a line of its own. Values across all
25,985 lines that carry the field:

| `decision` | `source` | other | count |
|---|---|---|---|
| accept | `config` | `reasonType` rule / classifier / mode / subcommandResults / other / none | 25,791 |
| reject | `config` | none / classifier / safetyCheck / asyncAgent | 109 |
| accept | `user_temporary` | `grantScope:"once"` | 83 |
| accept | `user_temporary` | `grantScope:"session"` | 1 |
| accept | `user_permanent` | `reasonType:"rule"` | 2 |
| reject | `user_reject` | none | 1 |

`config` means settings, rules, mode or the classifier decided, with no human
involved. `user_*` means the human clicked in a dialog.

**AskUserQuestion answer.** This is a `tool_result` whose `toolUseResult` holds
`questions`, `answers` and `annotations` (59 lines), and it always comes with
`permissionDecision.source:"user_temporary", grantScope:"once"`:

```json
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"Your questions have been answered: \"Initiative \"bd…","tool_use_id":"toolu_01UF8KjiKdvFSadDVEM5fwD8"}]},"timestamp":"2026-11-27T17:57:48.307Z","toolUseResult":{"questions":[…],"answers":{…},"annotations":{…}},"permissionDecision":{"decision":"accept","source":"user_temporary","grantScope":"once","reasonCode":"unknown"},"entrypoint":"cli","version":"2.1.332"}
```

Measured from the asking `tool_use` line, these lines arrive 7.3 s to 25.3 h
later (median 70 s). AskUserQuestion does no work after the answer, so the line
timestamp **is** the answer time. If the human picks "chat about this" instead
of answering, the line is `user_reject` with
`toolDenialKind:"user-rejected"` and
`userFeedback:"The user wants to clarify these questions.…"` (1 line).

**Permission dialog, approve.** This is the tool's ordinary `tool_result` with
`permissionDecision.source` set to `user_temporary` or `user_permanent` (Bash
22, EnterWorktree 2, an MCP tool 1). The line is written when the tool
**finishes**, so its timestamp is the approve click plus the tool's run time.
These lines arrive 1.8 s to 109 s after the `tool_use` (median 18.8 s). No
entry records the click itself. Here is an approved MCP call (trimmed):

```json
{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_01WcySuAASQG3Fx3A1hV8gVG","type":"tool_result","content":"{…}"}]},"timestamp":"2026-12-04T22:38:22.075Z","toolUseResult":"{…}","permissionDecision":{"decision":"accept","source":"user_temporary","grantScope":"once"},…}
```

**Permission dialog, deny.** The tool doesn't run, so the `tool_result` line's
timestamp is the click time. The source is `user_reject`, with
`is_error:true` and the content "The user doesn't want to proceed with this
tool use…".

**`toolDenialKind` is not a human marker.** Of its 90 `"user-rejected"`
values, most are automatic. They arrive a median 0.018 s after the `tool_use`,
for Monitor, Bash and WebFetch, and they include
`permissionDecision:{"decision":"reject","source":"config","reasonCode":"safetyCheck","circuitBreaker":"dangerousRemoval"}`,
which no human touched. Only `permissionDecision.source` says who decided.

## 6. Queued and interrupt messages, and their timestamps

There are three shapes. Each carries its own timestamp, but the timestamps mean
different things.

**a. Mid-turn message, absorbed into the running turn.** This is the common
case. The message is a `type:"attachment"` line, **not** a user line:

```json
{"type":"attachment","attachment":{"type":"queued_command","prompt":"pause once the current beads are closed","commandMode":"prompt","origin":{"kind":"human"},"humanTurn":true,"source_uuid":"739c15fc-…","delivery_id":"11e7ac5d-…","timestamp":"2026-11-29T09:27:50.558Z"},"timestamp":"2026-11-29T09:27:50.558Z",…}
```

The `queued_command` attachments split as 5 human
(`origin.kind:"human"`, `humanTurn:true`), 8 peer and 432 task-notification.
Its timestamp matches the `queue-operation` `enqueue` record to within 0.35 s in
each of the 4 pairs found (for example enqueue `2026-11-29T09:27:50.565Z`; later
`remove` `reason:"absorbed_mid_turn"` `09:28:29.514Z`). So **the attachment
timestamp is the human's send time.** `items.go` drops these today, because it
handles only `user` and `assistant` lines (`items.go:72`).

**b. Queued prompt delivered as its own turn.** This is a plain-string user
line with `promptSource:"queued"`:

```json
{"type":"user","message":{"role":"user","content":"yes"},"timestamp":"2026-11-18T05:56:09.680Z","permissionMode":"auto","origin":{"kind":"human"},"promptSource":"queued","turnOrigin":"human","turnPosition":{"promptIndex":3,"turnIndex":3},"entrypoint":"cli","version":"2.1.327"}
```

Its line timestamp is the **dequeue** time. It trails the matching `enqueue`
record by 0.07 s to 73.5 s across the 7 lines (for example enqueue
`05:56:02.476Z`, line `05:56:09.680Z`; another enqueue `20:13:51.828Z`, line
`20:15:05.282Z`). Two of the 7 carry `sentAtMs`, the send time in epoch ms
(`1795983231784` = `20:13:51.784Z`, 44 ms before its enqueue). The human's send
time is therefore `sentAtMs` when it is present, otherwise the
`queue-operation` `enqueue` record whose `content` matches. The line timestamp
is an upper bound.

**c. Interrupt (Esc).** This is a block-array user line written by the
harness. It carries its own timestamp:

```json
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]},"rowSource":"harness","timestamp":"2026-12-04T21:03:50.126Z","interruptedMessageId":"msg_011ChhN2PDRJL362cksiS5hK","entrypoint":"cli","version":"2.1.336"}
```

There are 19 such lines, all with no `origin` or `promptSource`. The line
records a human keystroke, but nothing in its fields says so. Only the
`[Request interrupted` text prefix identifies it, which is what `items.go:114`
already uses.

## 7. Other human-driven user lines that start with `<`

The current `<` rule drops these (`items.go:88`):

| body | marker | count | human? |
|---|---|---|---|
| `<command-message>…<command-name>/loop`, `/teach`, `/handoff` | `origin.kind:"human"`, `turnOrigin:"human"` | 19 | yes: a typed skill or slash command |
| `<command-message>…/loop` | `turnOrigin:"scheduled"` | 42 | no: a wakeup |
| `<command-name>/clear`, `/model` | no origin or turnOrigin fields | 26 | yes, but unmarked |
| `<bash-input>` (`!` command) | none | 12 | yes, but unmarked |
| `<bash-stdout>`, `<local-command-stdout>` | none, or `turnOrigin:"human"` on bash-stdout | 16 | no: output of the above |
| `<task-notification>` | `origin.kind:"task-notification"` | 256 | no |

Human-typed skill and slash commands do carry `origin.kind:"human"`, so a rule
that keys on `origin` picks them up without any special case. Built-in commands
and `!` input carry no marker. Counting them would need a tag-name allowlist
(`<command-name>` or `<bash-input>` with no `turnOrigin`, or with
`turnOrigin:"human"`). They are rare (38 lines in the corpus) and often sit
right next to a typed prompt.

## 8. The field-level rule

An entry counts as the human's own input, for cutting Active spans, if it
matches A, B, C or D below. Its timestamp is the human's moment (shown as
**ts**). Lines with `isSidechain:true` (subagent transcripts) never count.

- **A. Prompt line.** `type:"user"`, `origin.kind == "human"`, not `isMeta`, not
  `isCompactSummary`. The content may be a string or a block array; the body is
  the string or the first `text` block. **ts:** `sentAtMs` if present, else the
  line `timestamp` (for `promptSource:"queued"` that is the dequeue time, an
  upper bound; see §6b). **Exclude the first A-match of the session** (the
  launch prompt, §3).
- **B. Mid-turn message.** `type:"attachment"`,
  `attachment.type == "queued_command"`, `attachment.origin.kind == "human"`
  (`humanTurn:true`). Body: `attachment.prompt`. **ts:** the line `timestamp`
  (equals enqueue).
- **C. Dialog decision.** `type:"user"` `tool_result` line with
  `permissionDecision.source` in `user_temporary`, `user_permanent` or
  `user_reject`. This covers AskUserQuestion answers (`toolUseResult.answers`
  present) and permission approve or deny. **ts:** the line `timestamp`. That is
  exact for AskUserQuestion and for a deny. For an approve it is click plus tool
  run time; the click lies between the `tool_use` line's timestamp and this one.
- **D. Interrupt.** `type:"user"` whose first `text` block starts with
  `[Request interrupted`. **ts:** the line `timestamp`.

Everything else is machine-written and never counts:

- tool results with `permissionDecision.source:"config"` or with no decision
- `isMeta`
- `isCompactSummary`
- `sdk`, `system`, `task_notification`, `scheduled` and `peer` turns
- all other `attachment` lines
- `<bash-stdout>` and `<local-command-stdout>` lines

`<command-name>` and `<bash-input>` lines without `origin` are a choice for the
Spec (§7).

**Version floor.** The `origin`, `promptSource` and `turnOrigin` fields appear
on lines from 2.1.318 onward in the corpus, which is the oldest version present.
`permissionDecision` appears from about 2.1.330. A transcript older than these
lacks the markers, so rule A would find nothing in it.

## 9. What `items.go` must change

1. **Class human prompts by `origin.kind == "human"`, not by "plain string not
   starting with `<`"** (`items.go:87-95`). This fixes four things at once:
   - Compaction summaries stop being misread as human. Today they are a plain
     string with no `<` and no `isMeta`, so they become `human` (or even
     `prompt`), which would create a false active moment at every compaction.
   - Human slash and skill commands (`<command-message>` with `origin` human)
     start counting.
   - Block-array human messages start counting.
   - AFK `sdk` prompts and any future machine plain-string turn stop being
     classed human.
2. **Skip `isCompactSummary`** explicitly. Rule A already does this, but the
   check is cheap and guards a version that drops `origin`.
3. **Parse `type:"attachment"` with `attachment.type:"queued_command"` and a
   human origin** as a `human` item, timestamped at the attachment line. Today
   every attachment is discarded at `items.go:72`.
4. **Emit dialog decisions.** Read `permissionDecision` (and optionally
   `toolUseResult.answers`) on tool_result lines. The `Item` struct (`items.go:14-22`)
   has no field for them, so either add a kind (for example `answer` or
   `approval`) or a flag on `result`. A Work-log consumer then keys on it.
5. **Use `sentAtMs` when present** for the timestamp of a `human` item. A
   queued prompt's line timestamp lags the send by up to 73 s.
6. **Keep:** the `sawPrompt` launch-prompt exclusion (§3), the `isMeta` skip,
   the interrupt prefix match (`items.go:114`) and the `uuid` dedupe across
   handoffs.
7. **Renderer.** `transcript/render.go:168` groups `prompt`, `human` and
   `interrupt` as the human's voice, and it is unaffected by these changes. Any
   new kind from point 4 needs a case there if the transcript view should show
   it.

## Open questions / gaps

- **Pasted image or block-array typed prompt.** There is no instance in the
  1,388-file corpus, so its exact shape (block order, `imagePasteIds`, whether
  `origin` is present) is unverified. Rule A assumes `origin.kind:"human"` is
  present whatever the content form. Paste an image into a scratch session and
  check this before the Spec relies on it.
- **Permission approve click time.** No entry records the click. The approval
  is visible only on the tool_result written after the tool ran. Is "result
  time" accurate enough, or should the Spec take the `tool_use` timestamp as a
  lower bound? This matters only for long-running approved tools.
- **Built-in slash commands and `!` input** (`<command-name>`, `<bash-input>`)
  carry no origin marker. Should the Spec count them through a tag allowlist?
  (§7)
- **Format stability.** None of these fields is documented. They are observed
  on 2.1.318 to 2.1.341 only. A Claude Code upgrade can rename them silently,
  and the parser skips unknown shapes silently (`items.go:29-30`). Should the
  Spec carry a fixture test pinned to a real line of each shape?
- **Pre-2.1.318 transcripts** lack `origin` and `promptSource`. If the Work log
  must read older sessions, it needs a fallback, the current `<` heuristic plus
  an `isCompactSummary` skip.
