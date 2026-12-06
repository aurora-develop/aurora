#!/usr/bin/env bash
# Clone/update the unified fork and run the Go + React + PostgreSQL Docker stack.
# Usage: bash deploy_chatgptclone_from_github.sh
set -Eeuo pipefail
umask 077

REPO_URL="${REPO_URL:-git@github.com:ostaddehdari/chatgptclone.git}"
BRANCH="${BRANCH:-main}"
DEPLOY_DIR="${DEPLOY_DIR:-/opt/chatgptclone-live}"
EXPECTED_REPO='ostaddehdari/chatgptclone'

fail() { echo "ERROR: $*" >&2; exit 1; }
log() { printf '\n[chatgptclone / deploy] %s\n' "$*"; }
for cmd in git docker openssl curl; do command -v "$cmd" >/dev/null 2>&1 || fail "Missing command: $cmd"; done
docker compose version >/dev/null 2>&1 || fail 'Docker Compose v2 plugin is required'
docker info >/dev/null 2>&1 || fail 'Docker daemon is not available'
[[ "$BRANCH" =~ ^[A-Za-z0-9._/-]+$ ]] || fail 'Invalid BRANCH value'
[[ "$REPO_URL" =~ github\.com[:/]ostaddehdari/chatgptclone(\.git)?$ ]] || fail "Repository URL must target $EXPECTED_REPO"

if [[ -e "$DEPLOY_DIR" && ! -d "$DEPLOY_DIR/.git" ]]; then
  fail "Deployment path already exists and is not a Git checkout: $DEPLOY_DIR"
fi
if [[ ! -d "$DEPLOY_DIR/.git" ]]; then
  log "Cloning the $BRANCH branch from GitHub"
  mkdir -p "$(dirname "$DEPLOY_DIR")"
  git clone --branch "$BRANCH" --single-branch "$REPO_URL" "$DEPLOY_DIR"
fi
cd "$DEPLOY_DIR"
ORIGIN_URL="$(git config --get remote.origin.url)"
[[ "$ORIGIN_URL" =~ github\.com[:/]ostaddehdari/chatgptclone(\.git)?$ ]] || fail "Unexpected origin URL: $ORIGIN_URL"
[[ -z "$(git status --porcelain --untracked-files=all)" ]] || fail 'Deployment Git tree has uncommitted changes. Refusing to overwrite.'
log 'Updating source from GitHub (fast-forward only)'
git fetch origin "$BRANCH"
if [[ "$(git branch --show-current)" != "$BRANCH" ]]; then
  git switch "$BRANCH" || fail "Cannot switch to $BRANCH"
fi
git merge --ff-only "origin/$BRANCH" || fail 'Local and remote branches diverged. No force/reset performed.'

[[ -f docker-compose.yml && -f Dockerfile && -f scripts/init-env.sh ]] || \
  fail 'Missing unified-fork Docker assets. Did you push the integrated ZIP first?'
if [[ ! -f .env ]]; then
  log 'Creating fresh .env secrets (never printed, never pushed)'
  sh scripts/init-env.sh
fi
chmod 600 .env

# Show only non-secret deployment settings; never print .env contents.
WEB_PORT="$(sed -n 's/^WEB_PORT=//p' .env | tail -n 1)"
WEB_PORT="${WEB_PORT:-18082}"
[[ "$WEB_PORT" =~ ^[0-9]+$ ]] && (( 10#$WEB_PORT > 0 && 10#$WEB_PORT <= 65535 )) || fail 'Invalid WEB_PORT in .env'
log 'Validating Docker Compose configuration'
docker compose config -q
log 'Building the integrated Go + React app image'
docker compose build app
log 'Starting app and PostgreSQL (existing pgdata volume is preserved)'
docker compose up -d --no-build

log "Checking service health at http://127.0.0.1:$WEB_PORT/healthz"
READY=0
for _ in $(seq 1 40); do
  if curl --fail --silent --show-error --max-time 3 "http://127.0.0.1:$WEB_PORT/healthz" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 2
done

docker compose ps
if [[ "$READY" -ne 1 ]]; then
  echo "Health check failed. Inspect with: cd $DEPLOY_DIR && docker compose logs --tail=80 app" >&2
  exit 1
fi
log "SUCCESS. Local UI: http://127.0.0.1:$WEB_PORT/"
echo "Source revision: $(git rev-parse --short HEAD)"
echo 'Note: The app is bound to 127.0.0.1 only; publish through your own HTTPS reverse proxy when ready.'
echo 'Note: DEMO_OTP_ENABLED=true / code 12345 is for a trusted test environment only.'
