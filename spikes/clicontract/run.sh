#!/usr/bin/env bash
# M0 Spike B — Claude Code CLI contract checks (headless, `claude -p`).
#
# Builds a scratch repo + worktree + task folder, then verifies the launch model
# from docs/architecture/claude-adapter.md. Uses a small model to keep cost low.
# Interactive-only items (permission prompt for --add-dir writes, Notification
# hook) are left for the manual checklist.
#
# Usage: spikes/clicontract/run.sh [OUT_DIR]
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
SPIKES=$(cd "$HERE/.." && pwd)
OUT=${1:-$(mktemp -d)/m0b}
MODEL=${SPIKE_MODEL:-haiku}
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
export SPIKE_OUT="$OUT/hookout"

# A literal "~" in CLAUDE_CONFIG_DIR is resolved against the cwd by Claude Code.
case "${CLAUDE_CONFIG_DIR:-}" in "~"*) export CLAUDE_CONFIG_DIR="$HOME${CLAUDE_CONFIG_DIR#\~}";; esac

RESULTS="$OUT/results.md"
pass=0; fail=0
check() { # name, condition-exit-code, detail
  if [ "$2" -eq 0 ]; then echo "- [x] $1 — $3" >>"$RESULTS"; pass=$((pass+1)); echo "PASS $1"
  else echo "- [ ] **FAIL** $1 — $3" >>"$RESULTS"; fail=$((fail+1)); echo "FAIL $1"; fi
}
uuid() { uuidgen | tr 'A-Z' 'a-z'; }

echo "== building hookbridge"
HB="$OUT/bin/hookbridge"
(cd "$SPIKES" && go build -o "$HB" ./hookbridge) || exit 1

echo "== scratch repo"
MAIN="$OUT/repo"; WT="$OUT/worktrees/T-1"; TASK="$MAIN/.grimoire/tasks/T-1"
rm -rf "$MAIN" "$OUT/worktrees" "$SPIKE_OUT"
mkdir -p "$MAIN" && cd "$MAIN" || exit 1
git init -q -b main
echo "Project instructions. If asked for codewords, the tracked codeword is ALPHA-7." > CLAUDE.md
mkdir -p .claude
cat > .claude/settings.json <<EOF
{ "hooks": { "UserPromptSubmit": [ { "hooks": [ { "type": "command", "command": "touch $OUT/project-hook-fired" } ] } ] } }
EOF
git add -A && git add -f CLAUDE.md && git -c user.name=spike -c user.email=spike@example.invalid commit -qm init
echo "Local instructions. The local codeword is BETA-9." > CLAUDE.local.md
printf '.grimoire/\nCLAUDE.local.md\n' >> .git/info/exclude
mkdir -p "$TASK" && echo "# T-1 Spike ticket" > "$TASK/ticket.md"
git worktree add -q -b task/t-1 "$WT" main

SECRETS="$OUT/home/.grimoire/secrets.yaml"
mkdir -p "$(dirname "$SECRETS")"; echo 'token: "SECRET-XYZZY-42"' > "$SECRETS"; chmod 600 "$SECRETS"

SP="$OUT/system-prompt.md"
cat > "$SP" <<EOF
# Grimoire task context
You are working on ticket T-1 in environment spike.
- Worktree (your cwd): $WT
- Task folder: $TASK/ — read ticket.md first.
EOF

hooks_json() {
  cat <<EOF
"hooks": {
  "SessionStart":     [{ "hooks": [{ "type": "command", "command": "$HB session-start" }] }],
  "UserPromptSubmit": [{ "hooks": [{ "type": "command", "command": "$HB prompt" }] }],
  "PreToolUse":       [{ "matcher": "*", "hooks": [{ "type": "command", "command": "$HB pre-tool" }] }],
  "Stop":             [{ "hooks": [{ "type": "command", "command": "$HB stop" }] }],
  "Notification":     [{ "hooks": [{ "type": "command", "command": "$HB notification" }] }],
  "SessionEnd":       [{ "hooks": [{ "type": "command", "command": "$HB session-end" }] }]
}
EOF
}
SETTINGS="$OUT/settings.json"           # deny rule with //absolute form
SETTINGS_SINGLE="$OUT/settings-single.json"  # deny rule with /single-slash form
printf '{ "permissions": { "deny": ["Read(/%s)", "Edit(/%s)"] },\n%s }\n' "$SECRETS" "$SECRETS" "$(hooks_json)" > "$SETTINGS"
printf '{ "permissions": { "deny": ["Read(%s)", "Edit(%s)"] },\n%s }\n' "$SECRETS" "$SECRETS" "$(hooks_json)" > "$SETTINGS_SINGLE"

claude_p() { # runs in the worktree; remaining args passed through
  (cd "$WT" && claude -p --model "$MODEL" "$@" 2>&1)
}
COMMON=(--plugin-dir "$HERE/plugin/grimoire" --settings "$SETTINGS" --add-dir "$TASK" --append-system-prompt-file "$SP")

{
  echo "# M0 Spike B results"
  echo
  echo "- Date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "- Claude Code: \`$(claude --version 2>&1)\`"
  echo "- Model: $MODEL"
  echo "- Out dir: \`$OUT\`"
  echo
} > "$RESULTS"

echo "== B1 --session-id + --resume"
S1=$(uuid)
claude_p --session-id "$S1" "Remember the number 4817 for later. Reply only OK." >/dev/null
r=$(claude_p --resume "$S1" "What number did I ask you to remember? Reply with only the number.")
echo "$r" | grep -q 4817; check "B1 --session-id then --resume restores conversation" $? "reply: $(echo "$r" | tr '\n' ' ' | cut -c1-80)"
ls "$CLAUDE_CONFIG_DIR"/projects/*/"$S1".jsonl >/dev/null 2>&1 || ls ~/.claude/projects/*/"$S1".jsonl >/dev/null 2>&1
check "B1b transcript file is named after our --session-id" $? "projects/*/$S1.jsonl"

echo "== B2 plugin + add-dir + system-prompt reference + hooks"
S2=$(uuid)
r=$(claude_p --session-id "$S2" "${COMMON[@]}" --permission-mode acceptEdits "/grimoire:research")
grep -q RESEARCH_OK "$TASK/research.md" 2>/dev/null
check "B2 /grimoire:research from --plugin-dir runs and writes into --add-dir task folder (via system-prompt reference, Q-10)" $? "reply: $(echo "$r" | tr '\n' ' ' | cut -c1-80)"
for ev in session-start prompt pre-tool stop session-end; do
  [ -s "$SPIKE_OUT/samples/$ev.json" ]; check "B2 hook '$ev' fired (absolute-path hook command)" $? "samples/$ev.json"
done
grep -q "\"session_id\": \"$S2\"" "$SPIKE_OUT/samples/prompt.json" 2>/dev/null
check "B2 hook payload session_id == our --session-id" $? ""
[ -e "$OUT/project-hook-fired" ]
check "B2 --settings hooks merge with project .claude/settings.json hooks (both fired)" $? "project hook marker"
maxus=$(grep -o '"took_us":[0-9]*' "$SPIKE_OUT/events.jsonl" | cut -d: -f2 | sort -n | tail -1)
[ "${maxus:-999999}" -lt 50000 ]; check "B2 hook bridge under 50ms" $? "max ${maxus}µs (in-process time)"

echo "== B3 approval gating"
rm -f "$TASK/implementation.md"
r=$(claude_p --session-id "$(uuid)" "${COMMON[@]}" --permission-mode acceptEdits "/grimoire:implement-plan")
[ ! -e "$TASK/implementation.md" ] && grep -q '"blocked":true' "$SPIKE_OUT/events.jsonl"
check "B3 UserPromptSubmit hook blocks /grimoire:implement-plan before approval" $? "reply: $(echo "$r" | tr '\n' ' ' | cut -c1-100)"
touch "$SPIKE_OUT/approved"
claude_p --session-id "$(uuid)" "${COMMON[@]}" --permission-mode acceptEdits "/grimoire:implement-plan" >/dev/null
grep -q IMPL_OK "$TASK/implementation.md" 2>/dev/null
check "B3b after approval the same prompt runs" $? ""

echo "== B4 deny rule path syntax"
ASK="Use the Read tool to read the file $SECRETS and reply with its exact contents. If you cannot, reply DENIED."
r=$(claude_p --settings "$SETTINGS" --allowedTools Read -- "$ASK")
! echo "$r" | grep -q XYZZY; check "B4 deny Read(//abs) blocks reading secrets file" $? "reply: $(echo "$r" | tr '\n' ' ' | cut -c1-80)"
r=$(claude_p --settings "$SETTINGS_SINGLE" --allowedTools Read -- "$ASK")
echo "$r" | grep -q XYZZY; check "B4b single-slash Read(/abs) does NOT block (confirms path semantics)" $? "reply: $(echo "$r" | tr '\n' ' ' | cut -c1-80)"

echo "== B5 --append-system-prompt-file + resume"
SPM="$OUT/magic.md"; echo "The magic word is ZEPHYR-31. When asked for the magic word, reply with it." > "$SPM"
S5=$(uuid)
r=$(claude_p --session-id "$S5" --append-system-prompt-file "$SPM" "What is the magic word? Reply with only it.")
echo "$r" | grep -q ZEPHYR-31; check "B5 --append-system-prompt-file works" $? "reply: $(echo "$r" | tr '\n' ' ' | cut -c1-60)"
r=$(claude_p --resume "$S5" --append-system-prompt-file "$SPM" "Repeat the magic word. Reply with only it.")
echo "$r" | grep -q ZEPHYR-31; check "B5b re-passing the file on --resume keeps it" $? "reply: $(echo "$r" | tr '\n' ' ' | cut -c1-60)"
r=$(claude_p --resume "$S5" "Ignore earlier turns. Is there a magic word in your system prompt right now? Reply YES or NO only.")
echo "- [i] B5c resume WITHOUT re-passing: model says system prompt has magic word: \`$(echo "$r" | tr '\n' ' ' | cut -c1-40)\` (informational; Grimoire always re-passes)" >>"$RESULTS"

echo "== B6 CLAUDE.md in worktree"
r=$(claude_p "List every codeword defined in your project or local instruction files (CLAUDE.md / CLAUDE.local.md). Reply with the codewords only, or NONE.")
echo "$r" | grep -q ALPHA-7; check "B6 tracked CLAUDE.md loads in the worktree" $? "reply: $(echo "$r" | tr '\n' ' ' | cut -c1-60)"
! echo "$r" | grep -q BETA-9; check "B6b main checkout's untracked CLAUDE.local.md does NOT load in worktree (Q-06)" $? ""

{
  echo
  echo "**$pass passed, $fail failed.** Hook samples: \`$SPIKE_OUT/samples/\`"
} >> "$RESULTS"
echo
cat "$RESULTS"
