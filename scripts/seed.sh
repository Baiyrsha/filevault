#!/usr/bin/env bash
# Seeds demo accounts, a team and a welcome file into TeamVault.
# Usage:  scripts/seed.sh [gateway-url]      (default http://localhost:8090)
# Requires: curl, jq
set -euo pipefail

BASE="${1:-http://localhost:8090}"

command -v jq >/dev/null || { echo "error: jq is required" >&2; exit 1; }

register() { # username email password
  local code
  code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/api/auth/register" \
    -H 'Content-Type: application/json' \
    -d "{\"username\":\"$1\",\"email\":\"$2\",\"password\":\"$3\"}")
  case "$code" in
    201) echo "  + user $1 created" ;;
    409) echo "  = user $1 already exists" ;;
    *)   echo "error: register $1 failed (HTTP $code)" >&2; exit 1 ;;
  esac
}

login() { # username password -> token
  curl -s -X POST "$BASE/api/auth/login" -H 'Content-Type: application/json' \
    -d "{\"username\":\"$1\",\"password\":\"$2\"}" | jq -r .token
}

auth_post() { # path payload token
  curl -s -X POST "$BASE$1" -H 'Content-Type: application/json' \
    -H "Authorization: Bearer $3" -d "$2"
}

echo "Seeding TeamVault at $BASE"
register alice alice@teamvault.dev alice1234
register bob   bob@teamvault.dev   bob12345
register carol carol@teamvault.dev carol1234

ALICE=$(login alice alice1234)

# Team "design": alice owner, carol admin, bob member.
TEAM_ID=$(curl -s -H "Authorization: Bearer $ALICE" "$BASE/api/teams" \
  | jq -r '.teams[] | select(.name=="design") | .id' | head -n1)
if [ -z "$TEAM_ID" ]; then
  TEAM_ID=$(auth_post /api/teams '{"name":"design","description":"demo team"}' "$ALICE" | jq -r .team.id)
  echo "  + team 'design' created"
else
  echo "  = team 'design' already exists"
fi

add_member() { # username role
  local code
  code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/api/teams/$TEAM_ID/members" \
    -H 'Content-Type: application/json' -H "Authorization: Bearer $ALICE" \
    -d "{\"username\":\"$1\",\"role\":\"$2\"}")
  case "$code" in
    201) echo "  + $1 added to team ($2)" ;;
    409) echo "  = $1 already in team" ;;
    *)   echo "error: add $1 failed (HTTP $code)" >&2; exit 1 ;;
  esac
}
add_member carol admin
add_member bob member

# Welcome file owned by the team.
HAVE=$(curl -s -H "Authorization: Bearer $ALICE" "$BASE/api/files" \
  | jq -r '[.files[] | select(.name=="welcome.txt")] | length')
if [ "$HAVE" = "0" ]; then
  TMP=$(mktemp)
  cat > "$TMP" <<'EOF'
Welcome to TeamVault!

This file is shared with the "design" team.
Edit it, watch the version history, try a conflict:
  1) sign in as alice and bob in two browsers
  2) both edit this file without reloading
  3) the second save gets a 409 and a merge preview.
EOF
  curl -s -o /dev/null -X POST "$BASE/api/files" -H "Authorization: Bearer $ALICE" \
    -F "file=@$TMP;filename=welcome.txt" -F "team_id=$TEAM_ID" -F "comment=initial welcome note"
  rm -f "$TMP"
  echo "  + file 'welcome.txt' uploaded"
else
  echo "  = file 'welcome.txt' already exists"
fi

echo
echo "Done. Sign in at $BASE with:"
echo "  alice / alice1234   (owner of the team and the file)"
echo "  bob   / bob12345    (member)"
echo "  carol / carol1234   (admin)"
