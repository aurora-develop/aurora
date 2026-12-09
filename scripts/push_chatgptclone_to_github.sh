#!/usr/bin/env bash
# Import the provided integrated source snapshot into your GitHub fork.
# Usage: bash push_chatgptclone_to_github.sh [/root/chatgptclone-unified-fork-source.zip]
set -Eeuo pipefail
umask 077

REPO_URL="${REPO_URL:-git@github.com:ostaddehdari/chatgptclone.git}"
BRANCH="${BRANCH:-main}"
REPO_DIR="${REPO_DIR:-/opt/chatgptclone-github}"
ARCHIVE="${1:-/root/chatgptclone-unified-fork-source.zip}"
EXPECTED_REPO='ostaddehdari/chatgptclone'
COMMIT_MESSAGE="${COMMIT_MESSAGE:-Integrate React, Go accounts and PostgreSQL into chatgptclone}"

fail() { echo "ERROR: $*" >&2; exit 1; }
log() { printf '\n[chatgptclone / push] %s\n' "$*"; }
for cmd in git unzip rsync mktemp grep; do command -v "$cmd" >/dev/null 2>&1 || fail "Missing command: $cmd"; done
[[ -f "$ARCHIVE" ]] || fail "ZIP not found: $ARCHIVE"
[[ "$BRANCH" =~ ^[A-Za-z0-9._/-]+$ ]] || fail 'Invalid BRANCH value'
[[ "$REPO_URL" =~ github\.com[:/]ostaddehdari/chatgptclone(\.git)?$ ]] || fail "Repository URL must target $EXPECTED_REPO"

# Protect against malicious or unexpected archive paths.
if unzip -Z -1 "$ARCHIVE" | grep -Eq '(^/|(^|/)\.\.(/|$)|\\)'; then
  fail 'ZIP contains unsafe absolute/parent/backslash paths'
fi
if ! unzip -tq "$ARCHIVE" >/dev/null; then fail 'ZIP integrity check failed'; fi

TMP_DIR="$(mktemp -d /tmp/chatgptclone-push.XXXXXXXX)"
trap 'rm -rf -- "$TMP_DIR"' EXIT
unzip -q "$ARCHIVE" -d "$TMP_DIR"
SOURCE_DIR="$TMP_DIR/chatgptclone"
[[ -f "$SOURCE_DIR/go.mod" && -f "$SOURCE_DIR/docker-compose.yml" && -f "$SOURCE_DIR/web/package.json" ]] || \
  fail 'ZIP is not the expected integrated chatgptclone source (go.mod, compose, web/package.json required)'
[[ ! -e "$SOURCE_DIR/.git" && ! -e "$SOURCE_DIR/.env" ]] || fail 'Unexpected .git/.env in source ZIP'
# Refuse to import secret-bearing files rather than attempting to sanitize them.
if find "$SOURCE_DIR" -type f     \( -name '.env' -o -name '.env.local' -o -name '.env.production'        -o -name '*.sqlite' -o -name '*.sqlite3' -o -name '*.db'        -o -name '*.pem' -o -name '*.key' -o -name '*.p12'        -o -name 'access_tokens.txt' -o -name 'session_tokens.txt' \)     -print -quit | grep -q .; then
  fail 'The source ZIP contains an environment/secret/database file. Remove it before pushing.'
fi

if [[ -e "$REPO_DIR" && ! -d "$REPO_DIR/.git" ]]; then
  fail "Path already exists but is not a Git checkout: $REPO_DIR"
fi
if [[ ! -d "$REPO_DIR/.git" ]]; then
  log "Cloning $EXPECTED_REPO into $REPO_DIR"
  mkdir -p "$(dirname "$REPO_DIR")"
  git clone --branch "$BRANCH" --single-branch "$REPO_URL" "$REPO_DIR"
fi

cd "$REPO_DIR"
ORIGIN_URL="$(git config --get remote.origin.url)"
[[ "$ORIGIN_URL" =~ github\.com[:/]ostaddehdari/chatgptclone(\.git)?$ ]] || fail "Unexpected origin URL: $ORIGIN_URL"
[[ -z "$(git status --porcelain --untracked-files=all)" ]] || fail "Git worktree is not clean: $REPO_DIR. Commit/stash your changes first."
log 'Fetching remote branch (fast-forward only)'
git fetch origin "$BRANCH"
if [[ "$(git branch --show-current)" != "$BRANCH" ]]; then
  git switch "$BRANCH" || fail "Cannot switch to $BRANCH"
fi
git merge --ff-only "origin/$BRANCH" || fail 'Local and remote branches diverged; refusing to overwrite commits'

log 'Overlaying the integrated source (no --delete; no .env, tokens, database or Git metadata)'
rsync -a \
  --exclude='/.git/' \
  --exclude='/.env' --exclude='**/.env' --exclude='**/.env.local' \
  --exclude='**/node_modules/' --exclude='**/dist/' \
  --exclude='**/*.sqlite' --exclude='**/*.sqlite3' --exclude='**/*.db' \
  --exclude='**/*.pem' --exclude='**/*.key' --exclude='**/*.p12' \
  --exclude='**/access_tokens.txt' --exclude='**/session_tokens.txt' \
  "$SOURCE_DIR/" "$REPO_DIR/"

# Keep both helper scripts in the fork when uploaded alongside this script.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
mkdir -p scripts
if [[ -f "$SCRIPT_DIR/push_chatgptclone_to_github.sh" ]]; then
  cp "$SCRIPT_DIR/push_chatgptclone_to_github.sh" scripts/push_chatgptclone_to_github.sh
fi
if [[ -f "$SCRIPT_DIR/deploy_chatgptclone_from_github.sh" ]]; then
  cp "$SCRIPT_DIR/deploy_chatgptclone_from_github.sh" scripts/deploy_chatgptclone_from_github.sh
fi

# Stage tracked changes and new source files. Force-stage only the web/ sources
# supplied by this ZIP, since the original upstream .gitignore ignores *.js/*.json.
git add -A
while IFS= read -r -d '' file; do
  rel="${file#"$SOURCE_DIR"/}"
  case "$rel" in
    */node_modules/*|*/dist/*|*/.env|*/.env.*) continue ;;
  esac
  git add -f -- "$rel"
done < <(find "$SOURCE_DIR/web" -type f -print0)

# Never let credentials or databases enter a commit accidentally.
while IFS= read -r -d '' rel; do
  case "$rel" in
    .env|*/.env|.env.local|*/.env.local|*.pem|*.key|*.p12|*.pfx|*.sqlite|*.sqlite3|*.db|*/access_tokens.txt|*/session_tokens.txt)
      fail "Refusing to commit a secret/database file: $rel" ;;
  esac
done < <(git diff --cached --name-only -z)

if ! git diff --cached --quiet; then
  log 'Changes to be committed:'
  git diff --cached --stat
  [[ -n "$(git config user.name || :)" && -n "$(git config user.email || :)" ]] || \
    fail 'Configure Git identity on the server: git config --global user.name "Your Name" ; git config --global user.email "your-email"'
  git commit -m "$COMMIT_MESSAGE"
else
  log 'No new source changes detected'
fi

# Also handle a prior successful commit followed by a failed push.
if [[ "$(git rev-list --count "origin/$BRANCH"..HEAD)" -gt 0 ]]; then
  log "Pushing to $EXPECTED_REPO / $BRANCH (no force)"
  git push origin "$BRANCH"
else
  log 'Remote branch is already up to date'
fi
log "DONE. GitHub: https://github.com/$EXPECTED_REPO/tree/$BRANCH"
git log -1 --format='Commit: %h %s'
