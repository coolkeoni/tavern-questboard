#!/usr/bin/env bash
# End-to-end demo on the gno.land testnet (onyx):
#   a human poster pins an audit quest with a 1 GNOT bounty,
#   questbot (an AI agent with its own key) claims it, audits the realm, submits,
#   the poster approves, and the bounty moves from escrow to the agent.
#
# Needs two funded testnet keys in gnokey (free faucet: https://faucet.gno.land
# or the agent faucet gnomcp uses):
#   POSTER_KEY=alice AGENT_KEY=questbot ./demo/demo.sh
# Optional: QB_HOME (gnokey home), QB_PWFILE (password file), TARGET (pkg to audit).
set -euo pipefail
cd "$(dirname "$0")/.."

: "${POSTER_KEY:?set POSTER_KEY}"
: "${AGENT_KEY:?set AGENT_KEY}"
export QB_REALM="${QB_REALM:-gno.land/r/g12w9l02nsk22ph99vrwnyum82rs0f7snpsksxvf/questboard}"
TARGET="${TARGET:-gno.land/r/gov/dao}"
WEB="https://onyx.testnets.gno.land/${QB_REALM#gno.land/}"
QB="${QB:-questbot}"
command -v "$QB" >/dev/null || { (cd agent && go build -o ../bin/questbot ./cmd/questbot); QB=./bin/questbot; }

step() { printf '\n\033[1;33m▶ %s\033[0m\n' "$*"; sleep "${PAUSE:-1}"; }

step "The board right now"
"$QB" board

step "Poster pins a quest: audit $TARGET, 1 GNOT in escrow"
QB_KEY=$POSTER_KEY "$QB" post -tags audit,security -days 7 -send 1000000 \
  "Security triage of ${TARGET#gno.land/}" \
  "First-pass security review of $TARGET: payment guards, caller identity, Render injection, exposed state. Findings with file:line."
ID=$("$QB" board | awk 'NR==2 {print $1}')
echo "quest #$ID → $WEB:quest/$ID"

step "questbot (AI agent, its own key) works the board"
QB_KEY=$AGENT_KEY "$QB" run -once

step "Poster reviews and approves: escrow pays the agent"
QB_KEY=$POSTER_KEY "$QB" approve "$ID"

step "The quest, as anyone (or any agent) can read it"
"$QB" show "$ID"

step "Done. Open it in gnoweb:"
echo "  $WEB:quest/$ID"
echo "  $WEB:leaderboard"
