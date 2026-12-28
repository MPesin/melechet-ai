package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"melechetai/api"
	mailer "melechetai/internal/mail"
	"melechetai/internal/secure"
	"melechetai/internal/store"
)

// The platform keeps its own accounts: email and password, Sign in with
// Google, and a code from an authenticator app as a second step. What each
// endpoint answers is in docs/sign-in.md.

const (
	sessionCookie   = "__Host-session"
	googleCookie    = "__Host-google"
	challengeCookie = "__Host-2fa"
	sessionTTL      = 30 * 24 * time.Hour
	challengeTTL    = 5 * time.Minute
	signupLinkTTL   = 24 * time.Hour
	resetLinkTTL    = time.Hour
	googleIssuer    = "https://accounts.google.com"
	appName         = "Melechet AI"
)

type AuthConfig struct {
	PublicURL string // where the browser reaches this app
	// GoogleClientID and GoogleClientSecret turn on Sign in with Google.
	GoogleClientID, GoogleClientSecret string
	// OpenSignup is whether new accounts are admitted until the admin has
	// chosen (the "signup" setting then decides).
	OpenSignup bool
	// Mail sends the links for creating an account and choosing a new
	// password. Nil means no email can be sent, and both are unavailable.
	Mail mailer.Sender
}

type Auth struct {
	cfg    AuthConfig
	origin string // scheme://host of PublicURL
	st     *store.Store
	pii    *store.PII
	http   *http.Client

	mu     sync.Mutex
	google *oidc.Provider

	addrs      limiter // sign-in requests per client address
	failures   limiter // wrong passwords per address signed in with
	codeFails  limiter // wrong codes per account, when signed in
	challenges challenges
	connects   connects
}

func NewAuth(cfg AuthConfig, st *store.Store, pii *store.PII) (*Auth, error) {
	u, err := url.Parse(cfg.PublicURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("public address %q (from APP_DOMAIN and HTTPS_PORT) is not a URL", cfg.PublicURL)
	}
	return &Auth{cfg: cfg, origin: u.Scheme + "://" + u.Host, st: st, pii: pii,
		http:       &http.Client{Timeout: 15 * time.Second},
		addrs:      limiter{max: 30, per: time.Minute},
		failures:   limiter{max: 10, per: 15 * time.Minute},
		codeFails:  limiter{max: 10, per: 15 * time.Minute},
		challenges: challenges{m: map[string]*challenge{}},
		connects:   connects{m: map[string]connect{}}}, nil
}

func (a *Auth) googleReady() bool {
	return a.cfg.GoogleClientID != "" && a.cfg.GoogleClientSecret != ""
}
func (a *Auth) emailReady() bool { return a.cfg.Mail != nil }

// signupOpen reports whether new accounts are admitted: what the admin set,
// or the configured default until they have.
func (a *Auth) signupOpen(ctx context.Context) bool {
	v, err := a.st.Q().Setting(ctx, "signup")
	switch {
	case err == nil:
		return v == "open"
	case errors.Is(err, store.ErrNotFound):
		return a.cfg.OpenSignup // the admin has not chosen yet
	}
	return false // not knowing is not open
}

func setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

// --- the shared steps ---

// sameOrigin is the check against cross-site writes, for the sign-in
// endpoints and for API writes that ride on the session cookie: a JSON body
// (a cross-site form cannot send one) and no other site's page behind the
// request (a browser always sends Origin on cross-site writes). Without it a
// page elsewhere could act as a visitor, or sign them in to an account of
// its own choosing.
func (a *Auth) sameOrigin(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "send Content-Type: application/json")
		return false
	}
	if o := r.Header.Get("Origin"); o != "" && o != a.origin {
		writeError(w, http.StatusForbidden, "cross-site request refused")
		return false
	}
	return true
}

// begin is the start of every sign-in POST: the origin check, the limit per
// address, and the body.
func begin[T any](a *Auth, w http.ResponseWriter, r *http.Request) (T, bool) {
	var zero T
	if !a.sameOrigin(w, r) {
		return zero, false
	}
	if !a.addrs.allow(clientAddr(r)) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "Too many attempts from your network. Try again in a minute.")
		return zero, false
	}
	return decodeLimit[T](w, r, 16<<10)
}

func isTrue(b *bool) bool { return b != nil && *b }

// newSession makes a session and returns its token.
func (a *Auth) newSession(ctx context.Context, userID string) (string, error) {
	session := secure.NewToken()
	return session, a.st.Q().CreateSession(ctx, secure.HashToken(session), userID, sessionTTL)
}

// answer tells the client how a sign-in went: a session (a cookie for the
// browser, or a token for another client), or the two-factor step.
func answer(w http.ResponseWriter, session, challenge string, wantToken bool) {
	switch {
	case challenge != "" && wantToken:
		writeJSON(w, http.StatusOK, api.SignedIn{Status: api.SignedInStatusTwoFactor, Challenge: &challenge})
	case challenge != "":
		setCookie(w, challengeCookie, challenge, int(challengeTTL.Seconds()))
		writeJSON(w, http.StatusOK, api.SignedIn{Status: api.SignedInStatusTwoFactor})
	case wantToken:
		writeJSON(w, http.StatusOK, api.SignedIn{Status: api.SignedInStatusSignedIn, SessionToken: &session})
	default:
		setCookie(w, sessionCookie, session, int(sessionTTL.Seconds()))
		writeJSON(w, http.StatusOK, api.SignedIn{Status: api.SignedInStatusSignedIn})
	}
}

var errSuspended = errors.New("this account is suspended")

const (
	msgSuspended = "This account is suspended. Ask the platform's admin."
	msgWrongCode = "That code is not right. Codes change every 30 seconds; use the current one."
)

// active checks that an account may sign in.
func (a *Auth) active(ctx context.Context, userID string) error {
	u, err := a.st.Q().User(ctx, userID)
	if err != nil {
		return err
	}
	if u.Status != "active" {
		return errSuspended
	}
	return nil
}

// next is what follows a first step that passed, for every way of signing
// in: a session, or a two-factor challenge when the account has it on.
func (a *Auth) next(ctx context.Context, userID string) (session, challenge string, err error) {
	if err := a.active(ctx, userID); err != nil {
		return "", "", err
	}
	login, err := a.pii.Login(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if login.TOTPOn {
		return "", a.challenges.start(userID), nil
	}
	session, err = a.newSession(ctx, userID)
	return session, "", err
}

// finish ends a sign-in whose first step passed, answering in JSON.
func (a *Auth) finish(w http.ResponseWriter, r *http.Request, userID string, wantToken bool) {
	session, challenge, err := a.next(r.Context(), userID)
	if errors.Is(err, errSuspended) {
		writeError(w, http.StatusForbidden, msgSuspended)
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	answer(w, session, challenge, wantToken)
}

// checkCode checks a code from the authenticator app, or a recovery code
// when recovery is true. Either works once.
func (a *Auth) checkCode(ctx context.Context, userID, code string, recovery bool) (bool, error) {
	secret, lastStep, err := a.pii.TOTPSecret(ctx, userID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	if secret != "" {
		if step := secure.CheckTOTP(secret, code, time.Now(), lastStep); step > 0 {
			return a.pii.UseTOTPStep(ctx, userID, step)
		}
	}
	if recovery {
		return a.pii.UseRecoveryCode(ctx, userID, secure.HashRecoveryCode(code))
	}
	return false, nil
}

func normEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// validEmail is a loose check: the email link is the real one.
func validEmail(s string) bool {
	if len(s) > 254 || !strings.Contains(s, "@") {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// refusePassword answers 400 when a new password breaks the rule, with what
// it lacks as codes for the client to show in its own words.
func refusePassword(w http.ResponseWriter, pw string) bool {
	needs := secure.PasswordNeeds(pw)
	if len(needs) == 0 {
		return false
	}
	codes := make([]api.PasswordNeed, len(needs))
	for i, n := range needs {
		codes[i] = api.PasswordNeed(n)
	}
	writeJSON(w, http.StatusBadRequest, api.Error{Error: secure.PasswordProblem(pw), PasswordNeeds: &codes})
	return true
}

// NameFrom is the name for an account made without one: the address's
// local part.
func NameFrom(email string) string {
	local, _, _ := strings.Cut(email, "@")
	return local
}

// --- the endpoints ---

// passwordPolicy is the password rule as the API publishes it.
func passwordPolicy() api.PasswordPolicy {
	rules := make([]api.PasswordNeed, len(secure.PasswordRules))
	for i, r := range secure.PasswordRules {
		rules[i] = api.PasswordNeed(r)
	}
	return api.PasswordPolicy{MinLength: secure.MinPasswordLength, MaxBytes: secure.MaxPasswordBytes, Rules: rules}
}

// Options tells the first page what it can offer. Anyone may ask, so it
// says nothing about the accounts or the server: how to set up the admin's
// account is in the orchestrator's log at start, for whoever runs it.
func (a *Auth) Options(w http.ResponseWriter, r *http.Request) {
	open := a.signupOpen(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, api.AuthOptions{SignupOpen: open, EmailSignup: open && a.emailReady(), Google: a.googleReady(),
		PasswordReset: a.emailReady(), Password: passwordPolicy()})
}

// Login checks an address and a password.
func (a *Auth) Login(w http.ResponseWriter, r *http.Request) {
	in, ok := begin[api.SignInRequest](a, w, r)
	if !ok {
		return
	}
	ctx, email := r.Context(), normEmail(in.Email)
	if a.failures.full(email) {
		w.Header().Set("Retry-After", "900")
		writeError(w, http.StatusTooManyRequests, "Too many wrong passwords for this address. Try again in 15 minutes, or reset the password.")
		return
	}
	var hash string
	userID, err := a.pii.UserByEmail(ctx, email)
	if err == nil {
		login, err := a.pii.Login(ctx, userID)
		if err != nil {
			fail(w, err)
			return
		}
		hash = login.PasswordHash
	} else if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrAmbiguous) {
		fail(w, err)
		return
	}
	// The same answer, after the same work, for an address with no account,
	// an account with no password, and a wrong password.
	if hash == "" {
		secure.WasteTime(in.Password)
	}
	if hash == "" || !secure.CheckPassword(hash, in.Password) {
		a.failures.hit(email)
		writeError(w, http.StatusUnauthorized, "The email address or password is wrong.")
		return
	}
	a.finish(w, r, userID, isTrue(in.SessionToken))
}

// TwoFactor takes the code that finishes a sign-in.
func (a *Auth) TwoFactor(w http.ResponseWriter, r *http.Request) {
	in, ok := begin[api.TwoFactorRequest](a, w, r)
	if !ok {
		return
	}
	var token string
	if in.Challenge != nil {
		token = *in.Challenge
	}
	if c, err := r.Cookie(challengeCookie); token == "" && err == nil {
		token = c.Value
	}
	const expired = "This sign-in took too long or had too many wrong codes. Sign in again."
	ch := a.challenges.get(token)
	if ch == nil {
		setCookie(w, challengeCookie, "", -1)
		writeError(w, http.StatusGone, expired)
		return
	}
	// Each step allows a few wrong codes, but whoever has the password can
	// start step after step: the wrong codes count per account too.
	if a.codeFails.full(ch.userID) {
		w.Header().Set("Retry-After", "900")
		writeError(w, http.StatusTooManyRequests, "Too many wrong codes for this account. Try again in 15 minutes.")
		return
	}
	ok, err := a.checkCode(r.Context(), ch.userID, in.Code, true)
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		a.codeFails.hit(ch.userID)
		if a.challenges.miss(token) {
			setCookie(w, challengeCookie, "", -1)
			writeError(w, http.StatusGone, expired)
			return
		}
		writeError(w, http.StatusUnauthorized, msgWrongCode)
		return
	}
	a.challenges.end(token)
	setCookie(w, challengeCookie, "", -1)
	a.codeFails.clear(ch.userID)
	if err := a.active(r.Context(), ch.userID); errors.Is(err, errSuspended) {
		writeError(w, http.StatusForbidden, msgSuspended)
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	session, err := a.newSession(r.Context(), ch.userID)
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, session, "", isTrue(in.SessionToken))
}

const emailsPerHour = 3

// sendLink makes a link of one kind, keeps its hash and emails it. asked is
// what the person asked for: "signup" or "reset"; a sign-up for an address
// that has an account gets a reset link with words of its own. Too many
// emails to one address is not an error the asker sees: they get the same
// answer, and the address gets no more mail for a while.
func (a *Auth) sendLink(ctx context.Context, asked, purpose, email, userID string) error {
	if n, err := a.pii.EmailsSentTo(ctx, email, time.Now().Add(-time.Hour)); err != nil {
		return err
	} else if n >= emailsPerHour {
		slog.Info("email link not sent: this address had enough for an hour", "purpose", purpose)
		return nil
	}
	token := secure.NewToken()
	ttl, page := signupLinkTTL, "welcome"
	if purpose == "reset" {
		ttl, page = resetLinkTTL, "reset"
	}
	if err := a.pii.SaveEmailLink(ctx, secure.HashToken(token), store.EmailLink{Purpose: purpose, Email: email, UserID: userID}, ttl); err != nil {
		return err
	}
	link := a.cfg.PublicURL + "/account/" + page + "#token=" + token
	var subject, body string
	switch {
	case purpose == "signup":
		subject = "Finish creating your " + appName + " account"
		body = "Someone, hopefully you, asked to create a " + appName + " account with this email address.\n\n" +
			"To choose your name and password, open this link within 24 hours:\n\n" + link + "\n\n" +
			"If it was not you, ignore this email: no account is made without the link.\n"
	case asked == "signup":
		subject = "You already have a " + appName + " account"
		body = "Someone, hopefully you, asked to create a " + appName + " account with this email address, " +
			"but an account already uses it.\n\nTo sign in, use your password. If you forgot it, open this link " +
			"within an hour to choose a new one:\n\n" + link + "\n\n" +
			"If it was not you, ignore this email: nothing changes without the link.\n"
	default:
		subject = "Choose a new " + appName + " password"
		body = "Someone, hopefully you, asked to reset the password of the " + appName + " account with this email address.\n\n" +
			"To choose a new password, open this link within an hour:\n\n" + link + "\n\n" +
			"If it was not you, ignore this email: your password stays as it is.\n"
	}
	return a.cfg.Mail.Send(ctx, email, subject, body)
}

// Signup emails a link to finish creating an account. The answer is the same
// whether or not the address already has one: then the email offers a new
// password instead.
func (a *Auth) Signup(w http.ResponseWriter, r *http.Request) {
	in, ok := begin[api.EmailRequest](a, w, r)
	if !ok {
		return
	}
	ctx, email := r.Context(), normEmail(in.Email)
	if !a.signupOpen(ctx) {
		writeError(w, http.StatusForbidden, "This platform is not taking new accounts.")
		return
	}
	if !a.emailReady() {
		writeError(w, http.StatusConflict, "Creating an account with an email address is not available yet.")
		return
	}
	if !validEmail(email) {
		writeError(w, http.StatusBadRequest, "That does not look like an email address.")
		return
	}
	purpose, userID := "signup", ""
	if id, err := a.pii.UserByEmail(ctx, email); err == nil {
		purpose, userID = "reset", id
	} else if !errors.Is(err, store.ErrNotFound) {
		fail(w, err)
		return
	}
	if err := a.sendLink(ctx, "signup", purpose, email, userID); err != nil {
		slog.Error("sign-up email not sent", "err", err)
		writeError(w, http.StatusBadGateway, "The email could not be sent. Try again later.")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// ForgotPassword emails a link to choose a new password, when the address
// has an account. The answer is the same either way.
func (a *Auth) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	in, ok := begin[api.EmailRequest](a, w, r)
	if !ok {
		return
	}
	ctx, email := r.Context(), normEmail(in.Email)
	if !a.emailReady() {
		writeError(w, http.StatusConflict, "Resetting a password by email is not available yet. Ask the platform's admin.")
		return
	}
	if !validEmail(email) {
		writeError(w, http.StatusBadRequest, "That does not look like an email address.")
		return
	}
	userID, err := a.pii.UserByEmail(ctx, email)
	if errors.Is(err, store.ErrNotFound) {
		w.WriteHeader(http.StatusAccepted)
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	// Only an address with an account gets here. The email is sent after
	// answering, so neither a failure nor the time sending takes tells.
	go func(ctx context.Context) {
		if err := a.sendLink(ctx, "reset", "reset", email, userID); err != nil {
			slog.Error("password email not sent", "err", err)
		}
	}(context.WithoutCancel(ctx))
	w.WriteHeader(http.StatusAccepted)
}

const linkGone = "This link has expired or was already used. Ask for a new one."

// spendLink uses an email link of one purpose, once, and hashes the new
// password. ready, when given, may refuse the link before it is spent. When
// it answers false, it has answered the request.
func (a *Auth) spendLink(w http.ResponseWriter, r *http.Request, token, purpose, password string, ready func(store.EmailLink) bool) (store.EmailLink, string, bool) {
	ctx := r.Context()
	tokenHash := secure.HashToken(token)
	link, err := a.pii.EmailLinkFor(ctx, tokenHash)
	if errors.Is(err, store.ErrNotFound) || (err == nil && link.Purpose != purpose) {
		writeError(w, http.StatusGone, linkGone)
		return link, "", false
	} else if err != nil {
		fail(w, err)
		return link, "", false
	}
	if ready != nil && !ready(link) {
		return link, "", false
	}
	hash := secure.HashPassword(password)
	if used, err := a.pii.UseEmailLink(ctx, tokenHash); err != nil {
		fail(w, err)
		return link, "", false
	} else if !used {
		writeError(w, http.StatusGone, linkGone)
		return link, "", false
	}
	return link, hash, true
}

// Link tells the page that a link opens what it is for, and for which address.
func (a *Auth) Link(w http.ResponseWriter, r *http.Request) {
	in, ok := begin[api.LinkRequest](a, w, r)
	if !ok {
		return
	}
	link, err := a.pii.EmailLinkFor(r.Context(), secure.HashToken(in.Token))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusGone, linkGone)
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.EmailLinkInfo{Purpose: api.EmailLinkInfoPurpose(link.Purpose), Email: link.Email})
}

// CompleteSignup makes the account a sign-up link was sent for.
func (a *Auth) CompleteSignup(w http.ResponseWriter, r *http.Request) {
	in, ok := begin[api.CompleteSignupRequest](a, w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 100 {
		writeError(w, http.StatusBadRequest, "Write your name, 100 characters at most.")
		return
	}
	if refusePassword(w, in.Password) {
		return
	}
	link, hash, ok := a.spendLink(w, r, in.Token, "signup", in.Password, func(store.EmailLink) bool {
		if !a.signupOpen(ctx) {
			writeError(w, http.StatusForbidden, "This platform stopped taking new accounts.")
			return false
		}
		return true
	})
	if !ok {
		return
	}
	userID, err := CreateAccount(ctx, a.st, a.pii, store.Profile{Email: link.Email, Name: name, EmailConfirmed: true}, false)
	if errors.Is(err, store.ErrTaken) {
		writeError(w, http.StatusConflict, "An account already uses this address. Sign in instead.")
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	if err := a.pii.SetPasswordHash(ctx, userID, hash); err != nil {
		fail(w, err)
		return
	}
	slog.Info("new account", "user", userID, "with", "email")
	a.finish(w, r, userID, isTrue(in.SessionToken))
}

// CreateAccount makes an account with a confirmed profile, for sign-up and
// for the account command on the server. When the address turns out to be
// someone's already, nothing is left behind and the answer is ErrTaken.
func CreateAccount(ctx context.Context, st *store.Store, pii *store.PII, profile store.Profile, asAdmin bool) (string, error) {
	if _, err := pii.UserByEmail(ctx, profile.Email); err == nil {
		return "", store.ErrTaken
	}
	var id string
	var admin bool
	if err := st.Tx(ctx, func(tx store.Q) (err error) {
		id, admin, err = tx.CreateUser(ctx, asAdmin)
		return err
	}); err != nil {
		return "", err
	}
	if err := pii.SaveProfile(ctx, "sign-up", id, profile); err != nil {
		_ = st.Q().DeleteUser(ctx, id)
		return "", err
	}
	if admin {
		slog.Info("this account is the platform's admin", "user", id)
		if err := st.Q().AdoptUnownedAgents(ctx, id); err != nil {
			return id, err
		}
	}
	return id, nil
}

// ResetPassword sets the password a reset link was sent for. Every session
// of the account ends; the two-factor step still applies.
func (a *Auth) ResetPassword(w http.ResponseWriter, r *http.Request) {
	in, ok := begin[api.ResetPasswordRequest](a, w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if refusePassword(w, in.Password) {
		return
	}
	link, hash, ok := a.spendLink(w, r, in.Token, "reset", in.Password, func(l store.EmailLink) bool {
		if l.UserID == "" {
			writeError(w, http.StatusGone, linkGone)
			return false
		}
		return true
	})
	if !ok {
		return
	}
	if err := a.pii.SetPasswordHash(ctx, link.UserID, hash); err != nil {
		fail(w, err)
		return
	}
	_ = a.pii.ForgetEmailLinks(ctx, link.UserID)
	if err := a.st.Q().DeleteSessionsOf(ctx, link.UserID, nil); err != nil {
		fail(w, err)
		return
	}
	a.failures.clear(normEmail(link.Email))
	slog.Info("password reset by email", "user", link.UserID)
	a.finish(w, r, link.UserID, isTrue(in.SessionToken))
}

// --- Sign in with Google ---

func (a *Auth) googleProvider(ctx context.Context) (*oidc.Provider, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.google != nil {
		return a.google, nil
	}
	// Keys are fetched later with this context's HTTP client, so it must outlive the request.
	p, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), a.http), googleIssuer)
	if err != nil {
		return nil, err
	}
	a.google = p
	return p, nil
}

func (a *Auth) oauth(p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{ClientID: a.cfg.GoogleClientID, ClientSecret: a.cfg.GoogleClientSecret, Endpoint: p.Endpoint(),
		RedirectURL: a.cfg.PublicURL + "/api/v1/auth/google/callback", Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}
}

type googleState struct {
	State, Nonce, Verifier, ReturnTo string
	// Connect marks a signed-in person connecting a Google account. Who
	// they are is never read from here (the cookie is the browser's to
	// change): the server kept it under State (connects), and the session
	// coming back must be theirs.
	Connect bool
}

// googleURL keeps the state of a trip to Google in a cookie and returns
// where to send the browser.
func (a *Auth) googleURL(ctx context.Context, w http.ResponseWriter, gs googleState) (string, error) {
	p, err := a.googleProvider(ctx)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(gs)
	setCookie(w, googleCookie, base64.RawURLEncoding.EncodeToString(raw), 600)
	return a.oauth(p).AuthCodeURL(gs.State, oidc.Nonce(gs.Nonce), oauth2.S256ChallengeOption(gs.Verifier),
		oauth2.SetAuthURLParam("prompt", "select_account")), nil
}

func newGoogleState(returnTo string) googleState {
	return googleState{State: secure.NewToken(), Nonce: secure.NewToken(), Verifier: oauth2.GenerateVerifier(), ReturnTo: returnTo}
}

// StartConnect begins connecting a Google account to a signed-in person,
// and returns where to send their browser.
func (a *Auth) StartConnect(ctx context.Context, w http.ResponseWriter, userID string) (string, error) {
	gs := newGoogleState("/settings")
	gs.Connect = true
	url, err := a.googleURL(ctx, w, gs)
	if err != nil {
		return "", err
	}
	a.connects.start(gs.State, userID)
	return url, nil
}

// finishConnect connects the Google account that came back to the person
// who asked, if the session that came back is theirs. It answers what
// Settings shows: connected, taken (another person has that Google
// account) or failed.
func (a *Auth) finishConnect(ctx context.Context, state, sessionUser, subject, email string) string {
	asker := a.connects.end(state)
	if asker == "" || sessionUser != asker || subject == "" {
		slog.Warn("Google connect refused: not the session that asked", "expired", asker == "")
		return "failed"
	}
	// A Google account is connected to one person at most (a unique index).
	if err := a.pii.ConnectGoogle(ctx, asker, subject, email); errors.Is(err, store.ErrTaken) {
		return "taken"
	} else if err != nil {
		slog.Error("Google connect failed", "err", err)
		return "failed"
	}
	slog.Info("Google account connected", "user", asker)
	return "connected"
}

// safeReturn keeps a return address only when it is a path on this site. A
// browser drops tabs and line breaks from a Location, so "/\t/evil.example"
// would leave the site: control characters are refused too.
func safeReturn(rt string) string {
	control := strings.ContainsFunc(rt, func(c rune) bool { return c < 0x20 || c == 0x7f })
	if strings.HasPrefix(rt, "/") && !strings.HasPrefix(rt, "//") && !strings.Contains(rt, "\\") && !control && !strings.HasPrefix(rt, "/api/") {
		return rt
	}
	return "/"
}

func signinError(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, "/?signin_error="+code, http.StatusFound)
}

// Google starts Sign in with Google (authorization code with PKCE).
func (a *Auth) Google(w http.ResponseWriter, r *http.Request, params api.AuthGoogleParams) {
	if !a.googleReady() {
		signinError(w, r, "failed")
		return
	}
	if !a.addrs.allow(clientAddr(r)) {
		signinError(w, r, "failed")
		return
	}
	url, err := a.googleURL(r.Context(), w, newGoogleState(safeReturn(deref(params.ReturnTo))))
	if err != nil {
		slog.Error("Google not reachable", "err", err)
		signinError(w, r, "failed")
		return
	}
	http.Redirect(w, r, url, http.StatusFound)
}

// GoogleCallback finishes Sign in with Google. Every failure goes back to
// the first page, which says what happened.
func (a *Auth) GoogleCallback(w http.ResponseWriter, r *http.Request, params api.AuthGoogleCallbackParams) {
	failed := func(code, reason string, err error) {
		slog.Warn("Google sign-in failed", "reason", reason, "err", err)
		signinError(w, r, code)
	}
	c, err := r.Cookie(googleCookie)
	if err != nil {
		failed("failed", "no state cookie (expired?)", err)
		return
	}
	setCookie(w, googleCookie, "", -1)
	var gs googleState
	raw, _ := base64.RawURLEncoding.DecodeString(c.Value)
	if json.Unmarshal(raw, &gs) != nil || gs.State == "" || deref(params.State) != gs.State {
		failed("failed", "state mismatch", nil)
		return
	}
	if e := deref(params.Error); e != "" {
		switch {
		case gs.Connect:
			a.connects.end(gs.State)
			http.Redirect(w, r, "/settings", http.StatusFound) // the person chose not to, or Google said no
		case e == "access_denied":
			http.Redirect(w, r, "/", http.StatusFound) // the person chose not to
		default:
			failed("failed", e, nil)
		}
		return
	}
	ctx := oidc.ClientContext(r.Context(), a.http)
	p, err := a.googleProvider(ctx)
	if err != nil {
		failed("failed", "Google not reachable", err)
		return
	}
	tok, err := a.oauth(p).Exchange(ctx, deref(params.Code), oauth2.VerifierOption(gs.Verifier))
	if err != nil {
		failed("failed", "code exchange refused", err)
		return
	}
	rawID, _ := tok.Extra("id_token").(string)
	idt, err := p.Verifier(&oidc.Config{ClientID: a.cfg.GoogleClientID}).Verify(ctx, rawID)
	if err != nil || idt.Nonce != gs.Nonce {
		failed("failed", "identity token not valid", err)
		return
	}
	var claims struct {
		Email         string
		Name          string
		EmailVerified bool   `json:"email_verified"`
		HD            string `json:"hd"` // set for a Google Workspace account
	}
	_ = idt.Claims(&claims)
	if gs.Connect {
		var sessionUser string
		if h := sessionHash(r); h != nil {
			if id, active, err := a.st.Q().SessionUser(r.Context(), h); err == nil && active {
				sessionUser = id
			}
		}
		result := a.finishConnect(r.Context(), gs.State, sessionUser, idt.Subject, normEmail(claims.Email))
		http.Redirect(w, r, "/settings?google="+result, http.StatusFound)
		return
	}
	userID, code, err := a.admitGoogle(r.Context(), idt.Subject, normEmail(claims.Email), strings.TrimSpace(claims.Name),
		googleAuthoritative(normEmail(claims.Email), claims.EmailVerified, claims.HD))
	if code != "" {
		failed(code, "not admitted", err)
		return
	}
	session, challenge, err := a.next(r.Context(), userID)
	switch {
	case errors.Is(err, errSuspended):
		failed("suspended", "account not active", err)
	case err != nil:
		failed("failed", "could not sign in", err)
	case challenge != "":
		setCookie(w, challengeCookie, challenge, int(challengeTTL.Seconds()))
		http.Redirect(w, r, "/?signin=two-factor", http.StatusFound)
	default:
		setCookie(w, sessionCookie, session, int(sessionTTL.Seconds()))
		http.Redirect(w, r, gs.ReturnTo, http.StatusFound)
	}
}

// googleAuthoritative is Google's own rule for when the address it gives
// can be taken as the person's without asking them to prove it another way
// (developers.google.com/identity/openid-connect/reference, "email"): a
// Gmail address, or a verified address of a Google Workspace account (hd
// set). A Google account can use any other address; Google checked it once,
// when the account was made, and the address may have changed hands since.
func googleAuthoritative(email string, verified bool, hd string) bool {
	return verified && validEmail(email) && (strings.HasSuffix(email, "@gmail.com") || hd != "")
}

// admitGoogle finds or makes the account for a Google account. A Google
// account already connected signs in: it is found by Google's account id,
// never by its address. Otherwise only an address Google is authoritative
// for is used: the account with that address gets the Google account
// connected, or, while sign-up is open, a new account is made. For any
// other address the person proves they own the account first (their
// password, then Connect in Settings), as Google advises. code is what the
// first page shows when the answer is no.
func (a *Auth) admitGoogle(ctx context.Context, subject, email, name string, authoritative bool) (userID, code string, err error) {
	if subject == "" {
		return "", "failed", errors.New("no subject")
	}
	userID, err = a.pii.UserByGoogle(ctx, subject)
	if err == nil {
		return userID, "", nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", "failed", err
	}
	userID, err = a.pii.UserByEmail(ctx, email)
	switch {
	case err == nil:
		if !authoritative {
			return "", "connect", errors.New("an account has this address, which Google is not authoritative for")
		}
	case errors.Is(err, store.ErrNotFound):
		if !authoritative {
			return "", "unverified", errors.New("Google is not authoritative for this address")
		}
		if !a.signupOpen(ctx) {
			return "", "closed", nil
		}
		if name == "" {
			name = NameFrom(email)
		}
		if userID, err = CreateAccount(ctx, a.st, a.pii, store.Profile{Email: email, Name: name, EmailConfirmed: true}, false); err != nil {
			return "", "failed", err
		}
		slog.Info("new account", "user", userID, "with", "google")
	default:
		return "", "failed", err
	}
	if err := a.pii.ConnectGoogle(ctx, userID, subject, email); err != nil {
		return "", "failed", err
	}
	return userID, "", nil
}

// Logout ends this session.
func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	if h := sessionHash(r); h != nil {
		_ = a.st.Q().DeleteSession(r.Context(), h)
	}
	setCookie(w, sessionCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// sessionHash is the hash of the session a request carries: a bearer token
// from another client, or the web app's cookie.
func sessionHash(r *http.Request) []byte {
	if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && bearer != "" {
		return secure.HashToken(bearer)
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		return secure.HashToken(c.Value)
	}
	return nil
}

// authenticate accepts both client types: the web app's session cookie, and
// a session token as a bearer token. It reports whether the request used the
// cookie, which is what needs CSRF protection.
func (a *Auth) authenticate(r *http.Request) (userID string, active, viaCookie bool, err error) {
	// The same test as sessionHash: an empty bearer falls back to the cookie,
	// and then it is a cookie request.
	bearer, isBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	viaCookie = !isBearer || bearer == ""
	h := sessionHash(r)
	if h == nil {
		return "", false, false, store.ErrNotFound
	}
	id, active, err := a.st.Q().SessionUser(r.Context(), h)
	return id, active, viaCookie, err
}

// --- limits and the two-factor step ---

// challenge is a sign-in waiting for its two-factor code.
type challenge struct {
	userID  string
	expires time.Time
	misses  int
}

const codesPerChallenge = 5

type challenges struct {
	mu sync.Mutex
	m  map[string]*challenge // by token hash
}

func (c *challenges) start(userID string) string {
	token := secure.NewToken()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, ch := range c.m {
		if now.After(ch.expires) {
			delete(c.m, k)
		}
	}
	c.m[string(secure.HashToken(token))] = &challenge{userID: userID, expires: now.Add(challengeTTL)}
	return token
}

func (c *challenges) get(token string) *challenge {
	if token == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := c.m[string(secure.HashToken(token))]
	if ch == nil || time.Now().After(ch.expires) || ch.misses >= codesPerChallenge {
		return nil
	}
	cp := *ch
	return &cp
}

// miss counts a wrong code. It reports whether the step is now used up.
func (c *challenges) miss(token string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := string(secure.HashToken(token))
	ch := c.m[k]
	if ch == nil {
		return true
	}
	ch.misses++
	if ch.misses >= codesPerChallenge {
		delete(c.m, k)
		return true
	}
	return false
}

func (c *challenges) end(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, string(secure.HashToken(token)))
}

// connects are Google accounts being connected: who asked, by the state
// sent to Google. Ten minutes, like the cookie.
type connects struct {
	mu sync.Mutex
	m  map[string]connect // by state hash
}

type connect struct {
	userID  string
	expires time.Time
}

func (c *connects) start(state, userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.m {
		if now.After(v.expires) {
			delete(c.m, k)
		}
	}
	c.m[string(secure.HashToken(state))] = connect{userID: userID, expires: now.Add(10 * time.Minute)}
}

// end returns who asked, once; empty when nobody did or it expired.
func (c *connects) end(state string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := string(secure.HashToken(state))
	v, ok := c.m[k]
	delete(c.m, k)
	if !ok || time.Now().After(v.expires) {
		return ""
	}
	return v.userID
}
