# Developer setup

ExamSim runs locally with a React frontend, a Go API, and PostgreSQL. The dashboard, exam attempts, and PDF imports use the Go API. Opening `/exam` directly still opens the browser-only prototype.

## What runs where

| Part | Purpose | Address on your computer |
| --- | --- | --- |
| Vite frontend | Displays the website and forwards `/api` requests to Go | `http://127.0.0.1:5173` |
| Go API | Handles account creation, login, session checks, and logout | `http://127.0.0.1:8080` |
| PostgreSQL | Stores accounts and sessions | `127.0.0.1:5433` |
| pgAdmin desktop, optional | Lets you inspect the running database | Connect using the PostgreSQL address above |

Docker Compose runs Go and PostgreSQL together. The frontend runs in a separate terminal. pgAdmin is a database viewer; the application works with pgAdmin closed.

Inside Docker, Go connects to the database at `db:5432`. On your computer, pgAdmin connects through the published port `5433`.

## Prerequisites

- Git.
- Node.js 24 with npm.
- Docker Desktop, or Docker Engine with the Compose plugin, installed and running.
- Optional: pgAdmin desktop or another PostgreSQL client.

The standard Docker setup supplies Go 1.26 and PostgreSQL 17. A separate native installation of either is not required.

## 1. Get the source

For a new checkout:

```sh
git clone https://github.com/minwaiphyo/exam-sim.git
cd exam-sim
```

If the project is already cloned, open its folder and check out the branch you intend to run. `npm run dev` runs the checked-out files; it does not fetch changes from GitHub.

The **repository root** is the directory containing `compose.yaml`, `.env.example`, `api/`, and `web/`. Backend commands below run from that directory unless stated otherwise.

## 2. Create your local environment file

If `.env` already exists, keep it. For a new checkout, copy `.env.example` to `.env` in the repository root.

macOS or Linux:

```sh
cp .env.example .env
```

Windows PowerShell:

```powershell
Copy-Item .env.example .env
```

Open `.env` in your editor. Find `POSTGRES_PASSWORD=` and type a database password of your choosing immediately after the equals sign. This value is required before Compose can start.

Leave `EXAMSIM_COOKIE_SECURE=false` for the local HTTP setup. An HTTPS deployment must set it to `true`.

This database password lets Go and pgAdmin connect to PostgreSQL as the database user `examsim`. Your later ExamSim signup email and password are separate application credentials.

The real `.env` is ignored by Git. `.env.example` contains variable names and defaults, not a working database password.

## 3. Terminal 1: start the backend and database

With Docker running, execute this from the repository root:

```sh
docker compose up --build api
```

On the first run, Compose builds the Go development image with the pinned sqlc version and downloads PostgreSQL. It then:

1. Starts PostgreSQL and creates the `examsim` database and database user.
2. Waits for PostgreSQL to become healthy.
3. Runs Goose migrations from `api/db/migrations/`. The first two migrations also adopt the account and session tables from existing development volumes.
4. Runs `sqlc generate`, writing Go code to `api/internal/dbgen/`, then starts the Go API.

Wait for this line in the logs:

```text
ExamSim API listening on :8080
```

Keep this terminal running. Docker already runs the Go server; you do not also need to run `go run .`.

Open this URL in a browser:

```text
http://127.0.0.1:8080/api/health
```

Expected response:

```json
{"status":"ok"}
```

The database and tables are created by the setup above. You do not need to create them manually in pgAdmin.

## 4. Terminal 2: start the frontend

Open a second terminal in the repository root, then run:

```sh
cd web
npm ci
npm run dev
```

Expected startup output includes:

```text
Local: http://127.0.0.1:5173/
```

Keep this terminal running alongside Terminal 1. If PowerShell blocks the npm script launcher, use `npm.cmd ci` and `npm.cmd run dev` instead. The same convention applies to the npm commands below.

## 5. Create an application account

Open `http://127.0.0.1:5173/`. Without a session, the application redirects to sign-in.

1. Click **Create an account**.
2. Enter an email and a password of at least **12 characters**.
3. Click **Create account**.
4. Expect **Account created. Sign in to continue.** No verification email is sent.
5. Enter those same application credentials and click **Sign in**.
6. The dashboard opens and shows your email in the header.

Select the ready CS101 sample to start a practice assessment. **Sign out** is in the dashboard header. Sessions last eight hours. An expired session returns to sign-in without clearing account-scoped saved responses; the original exam deadline continues.

Use `127.0.0.1` consistently when testing. Browser cookies belong to their host; switching between `localhost` and `127.0.0.1` can look like a different login session.

| Frontend route | Screen |
| --- | --- |
| `/` | Paper dashboard, sign-in required |
| `/auth` | Sign-in and signup |
| `/exam` | Mock assessment, sign-in required |

## 6. Optional: connect pgAdmin desktop

Complete the backend startup and health check first. pgAdmin connects to the database Docker has already created.

1. Open pgAdmin and find **Servers** in the left sidebar.
2. Right-click **Servers** and choose **Register → Server…**.
3. In **General**, set **Name** to `ExamSim Local`. This is a label for the saved connection.
4. Open the **Connection** tab and fill in:

| Field | Value |
| --- | --- |
| Host name/address | `127.0.0.1` |
| Port | `5433` |
| Maintenance database | `examsim` |
| Username | `examsim` |
| Password | The database password in your local `.env` |
| Save password? | Optional |

5. Click **Save**.
6. Expand the left-hand tree:

```text
Servers
└── ExamSim Local
    └── Databases
        └── examsim
            └── Schemas
                └── public
                    └── Tables
                        ├── local_accounts
                        └── local_sessions
```

Right-click `local_accounts` and choose **View/Edit Data → All Rows** to inspect registered accounts. After signing into ExamSim, `local_sessions` contains a session record. Stored passwords and session tokens are represented by hashes.

If you already have other PostgreSQL connections in pgAdmin, keep those separate. The connection above targets this project's Docker database on port `5433`.

The [official pgAdmin server dialog documentation](https://www.pgadmin.org/docs/pgadmin4/latest/server_dialog.html) describes the connection fields.

## Daily development

Start Docker, then run the same backend and frontend commands in their two terminals. Run `npm ci` again when dependency changes require it.

React changes reload through Vite. After changing Go source, SQL queries, migrations, or sqlc configuration, restart the API from an additional terminal in the repository root:

```sh
docker compose restart api
```

The restart applies pending migrations and regenerates the Go query methods. After changing `api/Dockerfile.dev` or Compose settings, run `docker compose up -d --build api` to rebuild the image and apply the settings. Commit changes in `api/internal/dbgen/` together with their SQL inputs. Add new migration files for schema changes.

After changing `compose.yaml` or `.env`, stop the Compose terminal with **Ctrl+C** and run `docker compose up api` again. Use `docker compose up --build api` after changing the development Dockerfile or `api/.sqlc-version`.

To stop development, press **Ctrl+C** in the frontend and Compose terminals. To remove stopped project containers and their network:

```sh
docker compose down
```

The named `postgres_data` volume retains database contents across normal container restarts and `docker compose down`. Keep that volume when updating from the previous setup so accounts and sessions carry forward.

## Checks

Run checks in an additional terminal while the application remains running.

### Frontend build and browser checks

From `web/`:

```sh
npm run build
npx playwright install chromium
npm run test:e2e
```

Install Chromium once per development environment. These browser checks mock authentication responses and can start Vite automatically. They cover the UI, session-expiry handling, and preservation of pending responses.

To exercise real signup, cookie login, reload, and logout against your running local Go API and PostgreSQL:

```sh
npm run test:auth
```

This integration check creates a synthetic account in your configured development database. Run it against your local development setup.

### Go and PostgreSQL checks

With Compose running, execute these from the repository root:

```sh
docker compose exec -T -e "EXAMSIM_TEST_DATABASE_URL=postgres://examsim@db:5432/postgres?sslmode=disable" api go test ./...
docker compose exec -T api sqlc diff
docker compose exec -T api go vet ./...
docker compose exec -T api go build -o /tmp/examsim-api-check .
```

The test URL uses the API container's existing PostgreSQL credentials. Each database test creates and drops its own temporary schema and uses the same Goose migrations as local startup. Upgrade tests exercise both legacy database layouts.

For a native Go test run, set `EXAMSIM_TEST_DATABASE_URL` to a local test database before running `go test ./...` from `api/`. Without this variable, database-backed tests are skipped.

GitHub CI starts a PostgreSQL service for Go tests and runs `sqlc diff` with the version in `api/.sqlc-version`. The workflow also runs the frontend build, mocked browser checks, dependency audit, and secret scan.

For a future deployment, compile the API from the committed Go files. Build `./cmd/migrate` separately and run it before starting the API with the target PostgreSQL connection configured.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Vite reports `ECONNREFUSED 127.0.0.1:8080` | Vite is running, but the Go API is unreachable. Start Compose and wait for the API listening message. Check the health URL. |
| Compose says `POSTGRES_PASSWORD` is missing | Create `.env` beside `compose.yaml` and fill in the password. `.env.example` alone does not supply Compose values. |
| Docker cannot connect to its daemon | Open Docker Desktop and wait for its engine to start. |
| PostgreSQL reports password authentication failed | Check that `.env` uses the password chosen when this database volume was initialized. Editing `.env` does not reset an existing database role's password. |
| pgAdmin cannot connect | Check that the database is healthy and that pgAdmin desktop uses host `127.0.0.1`, port `5433`, username/database `examsim`, and the matching database password. |
| The browser shows only sign-in | An unsigned user is expected to see sign-in. Successful login redirects to the dashboard. Confirm the intended Git branch is checked out. |
| Signup still enforces an old password rule | Update the frontend code, refresh the page, and restart the API after backend edits. Both layers currently require 12 characters. |
| The app says it could not check the session | Check backend logs and PostgreSQL connectivity. A service outage is handled separately from an expired login. |
| Port `5173`, `8080`, or `5433` is occupied | Check for another running copy of Vite, a native Go server, or another container using that host port. |

From the repository root, inspect services and their logs with:

```sh
docker compose ps
docker compose logs --tail=100 api db
```

Related: [Project description](project-description.md) · [System design](system-design.md)

## Hybrid PDF import

Run `docker compose up -d --build api` to start the API with the CPU-only hybrid importer. See [PDF extraction benchmark](ocr-benchmark.md) for the review workflow and test results.

To let a language model work out the question structure, put a provider key in `.env` as `EXAMSIM_LLM_API_KEY`. A `COMMAND_CODE_API_KEY` entry also works. Then run `docker compose up -d api`. The API log shows `PDF import uses the claude-haiku-5-5 structure model`. Without a key, imports use the rule-based parser. See [How PDF import works](llm-import-pipeline.md) for the steps, settings, cost and test results.

## Email verification

Run `docker compose up -d api` from the repository root to start PostgreSQL, Mailpit, and the API with the new configuration. Open the app's signup screen and use a test email address. Open [the local Mailpit inbox](http://127.0.0.1:8025), copy the six-digit verification code, then verify and sign in. Mailpit keeps development messages local. Existing accounts can sign in with their original password to reach the verification screen and request a code.

### Password recovery

On the sign-in screen, select **Forgot password?** and enter your account email. Open the reset link in Mailpit and set a new password. The link expires after 30 minutes and can be used once. Resetting your password signs out your existing sessions. If the account was awaiting email verification, the reset confirms email ownership too.

The Go worker sends reset emails from a PostgreSQL queue and retries temporary delivery failures. Local reset links use the default frontend origin at `http://127.0.0.1:5173`.

### Auth rate limits

The Go API uses atomic PostgreSQL counters shared across API processes. Each window starts with its first request. The following limits apply to the auth routes:

| Action | Limit |
| --- | --- |
| Password checks across sign-in, verify email, and resend | 5 failed checks per email per 15 minutes and 120 requests per IP per 5 minutes. A correct password or a successful password reset clears the account counter. |
| Sign up | 30 requests per IP per 15 minutes |
| Resend verification email | 5 resends per email per hour, with the existing one-minute cooldown and five guesses per code |
| Request password recovery | 60 requests per IP per 15 minutes and 8 requests per email per hour, with the existing one-minute cooldown. The per-email cap keeps the generic confirmation and suppresses additional mail. |
| Submit a password reset link | 60 requests per IP per 15 minutes |

Visible throttling returns `429 Too Many Requests` with `Retry-After`. Counter keys use an HMAC of the normalized email or client IP, with IPv6 grouped by /64. The API prunes expired counters and logs aggregate throttle counts by policy.

By default the API uses the connection's remote address. If you deploy directly behind a reverse proxy, set `EXAMSIM_TRUSTED_AUTH_PROXIES` to that proxy's specific address or CIDR. Restrict direct access to the API and configure the proxy to sanitize inbound forwarding headers and append the actual connecting address to `X-Forwarded-For`. List each trusted proxy hop if there is more than one. In the local Vite setup, leave this setting empty and expect proxied requests to share the proxy's address.

### Production email with Resend

When a production host is ready, verify a sending domain in Resend and set these variables in the API runtime environment. [Resend domain setup](https://resend.com/docs/dashboard/domains/introduction) · [Resend SMTP settings](https://resend.com/docs/send-with-smtp)

| Variable | Production value |
| --- | --- |
| `EXAMSIM_PUBLIC_ORIGIN` | The public HTTPS frontend origin used in reset links |
| `EXAMSIM_SMTP_ADDR` | `smtp.resend.com:587` using STARTTLS |
| `EXAMSIM_SMTP_FROM` | A sender on your Resend-verified domain |
| `EXAMSIM_SMTP_USERNAME` | `resend` |
| `EXAMSIM_SMTP_PASSWORD` | Your Resend API key |
| `EXAMSIM_VERIFICATION_SECRET` | A stable, private random value of at least 32 characters |
| `EXAMSIM_COOKIE_SECURE` | `true` when served over HTTPS |

Keep the Resend key and verification secret in the hosting platform's secret settings, or in an ignored `.env.production` file on the server if you deploy with Compose. The repository's `compose.yaml` starts Mailpit for development. Use a production configuration that leaves Mailpit out.
