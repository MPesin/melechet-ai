# Sign-in

The platform keeps its own accounts. There is no separate identity service:
the orchestrator checks passwords, sends the email links, checks two-factor
codes and talks to Google itself. Everything a person sees is the web app's
own first page.

## How a person gets in

- **Email and password.** A new password has at least 10 characters, with
  a capital letter, a small letter, a number and a symbol, and no space or
  other whitespace (a letter with no case, as in Hebrew, counts as neither
  capital nor small). The rule lives in one place (`secure.PasswordNeeds`):
  `GET options` publishes it, a refused password is answered with what it
  lacks as codes (`password_needs`), and the web forms tick it off from the
  published rule as the person types. A password chosen before the rule
  keeps working. Passwords are stored as argon2id hashes (RFC 9106
  parameters) in the `app_pii` database. A wrong address and a wrong
  password get the same answer, in about the same time.
- **Sign in with Google**, when `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`
  are set, following Google's documentation:
  - A Google account is found by Google's account id (`sub`), never by its
    address, which "may not be unique… and could change over time".
  - **Connect a Google account** (Settings): a signed-in person proves the
    account is theirs with their password, then picks any Google account,
    Gmail or not. Their own address does not change. Who asked is kept on
    the server under the `state` sent to Google, once, for ten minutes; the
    session that comes back must be theirs, so another page cannot connect
    its Google account to someone else. A Google account belongs to one
    person. **Disconnect** needs the password, so it needs a password.
  - **By itself at sign-in**, only where Google is authoritative for the
    address: a `@gmail.com` address, or a verified address of a Google
    Workspace account (`hd` set). Then the account with that address gets
    the Google account connected, or, while sign-up is open, a new account
    is made. Any other address (a Google account can use any address, which
    Google checked once, when the account was made) is refused with
    `signin_error=connect` when an account has it, and `unverified` when
    none does: the person signs in with their password and connects Google
    in Settings, or creates an account by email.
  - The button follows Google's branding guidelines: Google's "G" in its own
    colours, and Google's button colours for the light and dark themes
    (`google-btn-*` in `theme.json`).
- **Two-factor**: a six-digit code from an authenticator app (TOTP,
  RFC 6238), asked after the password or after Google. Each code works once.
  Ten one-time recovery codes are given when it is turned on.

## Creating an account

The admin decides whether new people may create accounts (the **Admin**
page, or `SIGNUP=open` until they have chosen).

- **With an email address**, only when the platform can send email (`SMTP_*`
  in `.env`). The person gives their address; a link is sent to it; the link
  opens a page where they give their name and choose a password, and only
  then does the account exist. So every account has an address its owner
  proved they read, which invitations rely on. If the address already has
  an account, the email offers a password reset instead, and the page says
  the same thing either way.
- **With Google**, when it is set up and Google is authoritative for the
  address (Gmail or Google Workspace). No email is sent.
- An account made through the web app is never the admin. The admin's
  account is made on the server:

  ```
  docker compose exec orchestrator orchestrator account add you@example.com "Your Name"
  ```

  It asks for the password. The first account made this way is the admin.

## Account commands on the server

```
docker compose exec orchestrator orchestrator account add EMAIL [NAME]     # a new account; the first is the admin
docker compose exec orchestrator orchestrator account password EMAIL       # choose a new password for an account
docker compose exec orchestrator orchestrator account admin EMAIL [NAME]   # the admin's account signs in with EMAIL from now on (asks for a password)
docker compose exec orchestrator orchestrator account two-factor-off EMAIL # for a person who lost their authenticator and their codes
```

Passwords are read from the terminal, or from standard input when it is not
one. `account password` and `account two-factor-off` end the account's
sessions.

## Email

Any SMTP service works. Set in `.env`, then restart the orchestrator:

```
SMTP_HOST=smtp.resend.com
SMTP_PORT=587
SMTP_USERNAME=resend
SMTP_PASSWORD=re_...
SMTP_FROM=Melechet AI <signin@your-domain>
SMTP_TLS=starttls        # starttls (port 587), tls (port 465); none only for a catcher on the same host
```

Then **Admin** → **Send a test email**. Without `SMTP_HOST` the platform sends
nothing: creating an account with an email address and "Forgot password?"
are unavailable, and the first page says so.

## Limits

Per address that requests come from: 30 sign-in requests a minute. Per
account: 10 failed passwords in 15 minutes, then sign-in waits. A two-factor
step allows 5 codes, then sign-in starts again; an account allows 10 wrong
codes in 15 minutes over all its steps (and in Settings), then waits. At most
3 emails an hour go to one address. The limits are kept in memory, so a restart clears them.

## Endpoints

These run before there is a session. They are in `openapi.yaml` (tag
`auth`) with `security: []`, and everything under `/api/v1/auth/` is served
without the session check; a test holds the two to each other. A POST must
send `Content-Type: application/json` and, from a browser, come from the
app's own origin. Errors are `{"error": "..."}` like the rest of the API; a
refused new password adds `password_needs`, a list of `length`, `upper`,
`lower`, `digit`, `symbol`, `spaces` or `too_long`.

| Endpoint | Body | Answer |
|---|---|---|
| `GET options` | | `{signup_open, email_signup, google, password_reset, password: {min_length, max_bytes, rules}}`; nothing about the accounts, since anyone may ask |
| `POST login` | `{email, password, session_token?}` | `200 {status: "signed_in"}` with the session cookie, or `200 {status: "two_factor"}` with a short-lived `__Host-2fa` cookie; `401` wrong address or password; `403` suspended; `429` |
| `POST two-factor` | `{code, challenge?}` | `200 {status: "signed_in"}`; `401` wrong code; `410` the step expired, start again; `429` too many wrong codes for the account |
| `POST signup` | `{email}` | `202` always the same; `403` sign-up closed; `409` no email service |
| `POST link` | `{token}` | `200 {purpose: "signup" \| "reset", email}`; `410` used or expired |
| `POST signup/complete` | `{token, name, password}` | like `login` |
| `POST password/forgot` | `{email}` | `202` always the same; `409` no email service |
| `POST password/reset` | `{token, password}` | like `login`; every other session of the account ends |
| `GET google?return_to=/path` | | redirect to Google |
| `GET google/callback` | | redirect to `return_to`; to `/?signin=two-factor` when a code is needed; to `/?signin_error=closed\|unverified\|connect\|suspended\|failed`; after connecting from Settings, to `/settings?google=connected\|taken\|failed` |
| `POST logout` | | `204` |

Email links open `/account/welcome#token=…` (finish creating an account) and
`/account/reset#token=…` (choose a new password). The token is in the
fragment, so it never reaches a server log or a `Referer` header. A link
works once; a sign-up link for a day, a reset link for an hour.

**Clients other than the web app** send `"session_token": true` to `login`,
`two-factor`, `signup/complete` and `password/reset`. The answer then holds
`session_token` (sent as `Authorization: Bearer <session_token>`) instead of
setting a cookie, and a two-factor step answers `{status: "two_factor",
challenge}`, which goes back with the code.
