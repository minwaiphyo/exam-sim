# Local authentication


The implementation uses the existing Go handlers, plain SQL, and a small React `App` component. There is no authentication framework or token stored in JavaScript.

| Endpoint | Behavior |
| --- | --- |
| `POST /api/auth/signup` | Creates an account. Passwords must contain at least 12 characters. No verification email is sent. |
| `POST /api/auth/login` | Checks the password, records a session, and sets an HTTP-only cookie. |
| `GET /api/me` | Returns `{ "email": "your-account-email" }` for a valid session, or `401` when signed out or expired. |
| `POST /api/auth/logout` | Revokes the current browser's session and clears its cookie. Safe to repeat. |

A session lasts eight hours. The browser gets a random 32-byte token; `local_sessions` stores only its SHA-256 hash, account email, and expiry. Logging in rotates this browser's previous session. Other devices keep their own sessions. Cookies are HTTP-only, host-only, use `SameSite=Lax`, and cover `/`. Go's standard cross-origin protection rejects unsafe cross-origin browser requests. Set `EXAMSIM_COOKIE_SECURE=true` for an HTTPS deployment; keep it false for the local HTTP setup.

`App.tsx` checks `/api/me` before opening a practice screen, then rechecks every minute and on focus/reconnect. A `401` sends the user back to sign in without clearing browser answers or PDFs. A network/database error does not pretend the session expired. After signing into the same account, the original attempt and pending answers are restored; its original exam deadline continues. The session cookie is sent automatically with same-origin requests, never copied into local storage.

The dashboard displays the signed-in email and has a **Sign out** button. Browser-stored attempts, paper libraries, and paper selection are separated by account. This is local UI data separation; future exam API handlers must use `signedInEmail` in `api/local_sessions.go` to check the session and derive ownership from the server. There are no exam endpoints yet.

Review the code in this order:

1. `api/db/002_local_sessions.sql`: the session table.
2. `api/local_sessions.go`: create, look up, and revoke sessions.
3. `api/local_auth.go` and `api/main.go`: login integration and endpoint registration.
4. `web/src/AuthPage.tsx`: signup messages and the login redirect.
5. `web/src/App.tsx`: protected pages and session-expiry handling.

Related: [Developer setup](developer-setup.md) · [Frontend prototype](frontend-prototype.md)
