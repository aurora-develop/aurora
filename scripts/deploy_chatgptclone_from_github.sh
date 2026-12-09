#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

REPO_DIR="${DEPLOY_DIR:-/opt/chatgptclone-live}"
BRANCH="${BRANCH:-main}"
REPO_URL='ssh://git@ssh.github.com:443/ostaddehdari/chatgptclone.git'
fail(){ echo "ERROR: $*" >&2; exit 1; }
log(){ printf '\n[chatgptclone/deploy] %s\n' "$*"; }
for c in git docker curl openssl; do command -v "$c" >/dev/null || fail "Missing command: $c"; done
docker compose version >/dev/null 2>&1 || fail 'Docker Compose v2 is required'
docker info >/dev/null 2>&1 || fail 'Docker daemon is not available'

KEY="$(ssh -G github-ostaddehdari 2>/dev/null | awk '$1=="identityfile" {print $2; exit}')"
if [[ -n "$KEY" && -f "$KEY" ]]; then
  export GIT_SSH_COMMAND="ssh -i $KEY -o IdentitiesOnly=yes -p 443"
fi
if [[ ! -d "$REPO_DIR/.git" ]]; then
  [[ ! -e "$REPO_DIR" ]] || fail "Deployment directory exists but is not a Git checkout: $REPO_DIR"
  mkdir -p "$(dirname "$REPO_DIR")"
  log 'Cloning repository'
  git clone --branch "$BRANCH" --single-branch "$REPO_URL" "$REPO_DIR"
fi
cd "$REPO_DIR"
git config --local core.sshCommand "${GIT_SSH_COMMAND:-ssh -p 443}"
[[ -z "$(git status --porcelain --untracked-files=all)" ]] || fail 'Deployment checkout is dirty; refusing to overwrite'
log 'Updating source from GitHub'
git fetch origin "$BRANCH"
git merge --ff-only "origin/$BRANCH"
[[ -f docker-compose.yml && -f scripts/init-env.sh ]] || fail 'Unified project files are missing'
if [[ ! -f .env ]]; then log 'Creating first-run secrets'; sh scripts/init-env.sh; fi
chmod 600 .env

# Read optional GHCR credentials without sourcing .env or printing secrets.
GHCR_USERNAME="$(sed -n 's/^GHCR_USERNAME=//p' .env | tail -n1)"
GHCR_TOKEN="$(sed -n 's/^GHCR_TOKEN=//p' .env | tail -n1)"
if [[ -n "$GHCR_USERNAME" && -n "$GHCR_TOKEN" ]]; then
  printf '%s' "$GHCR_TOKEN" | docker login ghcr.io -u "$GHCR_USERNAME" --password-stdin >/dev/null
fi
unset GHCR_TOKEN

if grep -q '^COOKIE_SECURE=' .env; then sed -i 's/^COOKIE_SECURE=.*/COOKIE_SECURE=true/' .env; else printf '\nCOOKIE_SECURE=true\n' >> .env; fi
chmod 600 .env

log 'Validating Compose configuration'
docker compose config -q
log 'Pulling the image built by GitHub Actions (no local Go/npm build)'
if ! docker compose pull app postgres; then
  fail 'Image pull failed. Wait for the GitHub Actions image build to succeed. If GHCR package is private, set GHCR_USERNAME and GHCR_TOKEN in this directory .env, or make the package public.'
fi
log 'Starting the unified app and PostgreSQL'
docker compose up -d --no-build
WEB_PORT="$(sed -n 's/^WEB_PORT=//p' .env | tail -n1)"; WEB_PORT="${WEB_PORT:-18082}"
READY=0
for _ in $(seq 1 45); do
  if curl --fail --silent --max-time 3 "http://127.0.0.1:$WEB_PORT/healthz" >/dev/null 2>&1; then READY=1; break; fi
  sleep 2
done
docker compose ps
[[ "$READY" == 1 ]] || { docker compose logs --tail=80 app >&2; fail 'App health check failed'; }
log "Application is healthy at http://127.0.0.1:$WEB_PORT/healthz"
