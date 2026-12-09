# chatgptclone — integrated source manifest

**Base**: user-supplied `chatgptclone-main.zip` (Go engine), retained as the root of repository.

**Merged**: frontend from the previously developed React interface, platform Go code and migrations inside `internal/platform`, and one embedded React static server under `internal/webapp`.

**Changed**: `main.go` hosts both platform and engine handlers inside one process; `go.mod` module renamed to match GitHub repository; root `Dockerfile` builds React and Go in one image; `docker-compose.yml` runs only app+PostgreSQL; PostgreSQL `media_objects` holds bytea content; `scripts/init-env.sh` initializes secrets.

**Not included**: old Node.js backend, standalone Go API container, separate Nginx container, SQLite migration, ChatGPT Projects, ChatGPT plugins.

**Cautions**: no Docker/Go 1.26 build could be run in the current offline authoring environment. The original engine still supports upstream accounts from text files rather than PostgreSQL; those credentials are NOT automatically migrated. The engine is a shared global pool and must not be presented as a fully isolated per-user upstream account pool. Engine image/audio requires available upstream accounts. Test integration in an isolated environment before production.
