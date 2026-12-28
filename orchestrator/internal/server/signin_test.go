package server

import (
	"melechetai/api"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"melechetai/internal/secure"
	"melechetai/internal/store"
)

// mailbox keeps what would have been emailed.
type mailbox struct {
	mu   sync.Mutex
	sent []sentMail
}

type sentMail struct{ to, subject, body string }

func (m *mailbox) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{to, subject, body})
	return nil
}

// last is the newest email to an address, and how many it got.
func (m *mailbox) last(to string) (sentMail, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out sentMail
	n := 0
	for _, s := range m.sent {
		if s.to == to {
			out, n = s, n+1
		}
	}
	return out, n
}

// await is the newest email to an address, waiting for one that is sent
// after the answer.
func (m *mailbox) await(t *testing.T, to string) sentMail {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if s, n := m.last(to); n > 0 {
			return s
		}
	}
	t.Fatalf("no email to %s", to)
	return sentMail{}
}

var linkToken = regexp.MustCompile(`/account/(welcome|reset)#token=([A-Za-z0-9_-]+)`)

func tokenIn(t *testing.T, m sentMail) (page, token string) {
	t.Helper()
	g := linkToken.FindStringSubmatch(m.body)
	if g == nil {
		t.Fatalf("no link in the email %q", m.body)
	}
	return g[1], g[2]
}

// browser is a visitor with a cookie jar and an address of its own.
type browser struct {
	w       *world
	addr    string
	cookies map[string]string
}

var browserSeq int

func (w *world) browser() *browser {
	browserSeq++
	return &browser{w: w, addr: fmt.Sprintf("198.51.100.%d", browserSeq%250+1), cookies: map[string]string{}}
}

func (b *browser) do(method, path, body string) (int, map[string]any) {
	b.w.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://app.test")
	req.Header.Set("X-Forwarded-For", b.addr)
	for k, v := range b.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	b.w.srv.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (b *browser) signedInAs() string {
	code, me := b.do("GET", "/me", "")
	if code != http.StatusOK {
		return ""
	}
	return me["id"].(string)
}

func jsonOf(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }

func (w *world) withPassword(p person, pw string) {
	w.t.Helper()
	if err := w.pii.SetPasswordHash(context.Background(), p.id, secure.HashPassword(pw)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) setSignup(v string) {
	w.t.Helper()
	if err := w.st.Q().SetSetting(context.Background(), "signup", v); err != nil {
		w.t.Fatal(err)
	}
}

func TestPasswordSignIn(t *testing.T) {
	w := newWorld(t)
	alice := w.person("alice")
	w.withPassword(alice, "a long enough password")
	b := w.browser()

	code, wrong := b.do("POST", "/auth/login", jsonOf(map[string]any{"email": alice.email, "password": "not the password"}))
	if code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	code, nobody := b.do("POST", "/auth/login", jsonOf(map[string]any{"email": "nobody@example.test", "password": "not the password"}))
	if code != http.StatusUnauthorized || nobody["error"] != wrong["error"] {
		t.Errorf("an unknown address answers differently from a wrong password: %d %v / %v", code, nobody, wrong)
	}
	code, out := b.do("POST", "/auth/login", jsonOf(map[string]any{"email": strings.ToUpper(alice.email), "password": "a long enough password"}))
	if code != http.StatusOK || out["status"] != "signed_in" {
		t.Fatalf("the right password: %d %v", code, out)
	}
	if b.signedInAs() != alice.id {
		t.Fatal("the session is not alice's")
	}
	b.do("POST", "/auth/logout", "")
	if b.signedInAs() != "" {
		t.Error("still signed in after signing out")
	}

	// Another client asks for a token instead of a cookie.
	code, out = w.browser().do("POST", "/auth/login", jsonOf(map[string]any{"email": alice.email, "password": "a long enough password", "session_token": true}))
	tok, _ := out["session_token"].(string)
	if code != http.StatusOK || tok == "" {
		t.Fatalf("no session token: %d %v", code, out)
	}
	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	w.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), alice.id) {
		t.Errorf("the bearer token does not work: %d", rec.Code)
	}

	// Another site's page cannot sign a visitor in, and a form post is refused.
	req = httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(jsonOf(map[string]any{"email": alice.email, "password": "a long enough password"})))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.test")
	rec = httptest.NewRecorder()
	w.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("a cross-site sign-in got %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader("email=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	w.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a form post got %d", rec.Code)
	}

	// Ten wrong passwords stop sign-in for that address, from any network.
	for i := 0; i < 10; i++ {
		w.browser().do("POST", "/auth/login", jsonOf(map[string]any{"email": alice.email, "password": fmt.Sprintf("guess number %d", i)}))
	}
	if code, _ := w.browser().do("POST", "/auth/login", jsonOf(map[string]any{"email": alice.email, "password": "a long enough password"})); code != http.StatusTooManyRequests {
		t.Errorf("after ten wrong passwords: %d", code)
	}

	// A suspended account does not get in.
	bob := w.person("bob")
	w.withPassword(bob, "bob's own password")
	if err := w.st.Q().SetUserStatus(context.Background(), bob.id, "suspended"); err != nil {
		t.Fatal(err)
	}
	if code, _ := w.browser().do("POST", "/auth/login", jsonOf(map[string]any{"email": bob.email, "password": "bob's own password"})); code != http.StatusForbidden {
		t.Errorf("a suspended account: %d", code)
	}
}

func TestAddressLimit(t *testing.T) {
	w := newWorld(t)
	b := w.browser()
	for i := 0; i < 30; i++ {
		b.do("POST", "/auth/login", `{"email":"x@example.test","password":"y"}`)
	}
	if code, _ := b.do("POST", "/auth/login", `{"email":"x@example.test","password":"y"}`); code != http.StatusTooManyRequests {
		t.Errorf("request 31 in a minute from one address: %d", code)
	}
}

func TestSignupByEmail(t *testing.T) {
	w := newWorld(t)
	existing := w.person("existing")
	email := fmt.Sprintf("newcomer-%d@example.test", time.Now().UnixNano())
	b := w.browser()

	w.setSignup("closed")
	if code, _ := b.do("POST", "/auth/signup", jsonOf(map[string]any{"email": email})); code != http.StatusForbidden {
		t.Fatalf("sign-up while closed: %d", code)
	}
	w.setSignup("open")
	if code, _ := b.do("POST", "/auth/signup", jsonOf(map[string]any{"email": "not an address"})); code != http.StatusBadRequest {
		t.Errorf("a malformed address: %d", code)
	}
	code, _ := b.do("POST", "/auth/signup", jsonOf(map[string]any{"email": email}))
	if code != http.StatusAccepted {
		t.Fatalf("sign-up: %d", code)
	}
	// An address that has an account gets the same answer, and an email
	// that offers a new password instead.
	if code, _ := b.do("POST", "/auth/signup", jsonOf(map[string]any{"email": existing.email})); code != http.StatusAccepted {
		t.Errorf("sign-up with a taken address: %d", code)
	}
	if m, _ := w.mail.last(existing.email); !strings.Contains(m.subject, "already have") {
		t.Errorf("the owner of a taken address got %q", m.subject)
	} else if page, _ := tokenIn(t, m); page != "reset" {
		t.Errorf("the taken address got a %s link", page)
	}

	m, _ := w.mail.last(email)
	page, token := tokenIn(t, m)
	if page != "welcome" {
		t.Fatalf("the sign-up email links to %s", page)
	}
	// No account exists until the link is followed.
	if _, err := w.pii.UserByEmail(context.Background(), email); err == nil {
		t.Fatal("an account exists before the link was followed")
	}
	code, link := b.do("POST", "/auth/link", jsonOf(map[string]any{"token": token}))
	if code != http.StatusOK || link["purpose"] != "signup" || link["email"] != email {
		t.Fatalf("the link: %d %v", code, link)
	}
	if code, _ := b.do("POST", "/auth/signup/complete", jsonOf(map[string]any{"token": token, "name": "New Comer", "password": "short"})); code != http.StatusBadRequest {
		t.Errorf("a short password: %d", code)
	}
	if code, out := b.do("POST", "/auth/signup/complete", jsonOf(map[string]any{"token": token, "name": "New Comer", "password": "onlysmall-letters"})); code != http.StatusBadRequest ||
		out["error"] != "The password needs a capital letter and a number." {
		t.Errorf("a password with no capital or number: %d %v", code, out)
	}
	if code, out := b.do("POST", "/auth/signup/complete", jsonOf(map[string]any{"token": token, "name": "New Comer", "password": "Has spaces 2026!"})); code != http.StatusBadRequest ||
		out["error"] != "The password cannot contain spaces." {
		t.Errorf("a password with spaces: %d %v", code, out)
	}
	code, out := b.do("POST", "/auth/signup/complete", jsonOf(map[string]any{"token": token, "name": "New Comer", "password": "A-good-long-password-1"}))
	if code != http.StatusOK || out["status"] != "signed_in" {
		t.Fatalf("finishing sign-up: %d %v", code, out)
	}
	id := b.signedInAs()
	if id == "" {
		t.Fatal("not signed in after sign-up")
	}
	if u, _ := w.st.Q().User(context.Background(), id); u.IsAdmin {
		t.Error("an account made on the web is the admin")
	}
	if found, err := w.pii.UserByEmail(context.Background(), email); err != nil || found != id {
		t.Errorf("the new account's address is not confirmed: %v", err)
	}
	if code, _ := w.browser().do("POST", "/auth/signup/complete", jsonOf(map[string]any{"token": token, "name": "Again", "password": "A-good-long-password-1"})); code != http.StatusGone {
		t.Errorf("a sign-up link followed twice: %d", code)
	}
	if code, _ := w.browser().do("POST", "/auth/login", jsonOf(map[string]any{"email": email, "password": "A-good-long-password-1"})); code != http.StatusOK {
		t.Errorf("signing in with the new account: %d", code)
	}

	// At most three emails an hour go to one address; the asker cannot tell.
	other := fmt.Sprintf("flooded-%d@example.test", time.Now().UnixNano())
	for i := 0; i < 5; i++ {
		if code, _ := w.browser().do("POST", "/auth/signup", jsonOf(map[string]any{"email": other})); code != http.StatusAccepted {
			t.Fatalf("sign-up %d: %d", i, code)
		}
	}
	if _, n := w.mail.last(other); n != emailsPerHour {
		t.Errorf("%d emails went to one address in an hour", n)
	}
}

func TestNoEmailService(t *testing.T) {
	w := newWorld(t)
	w.setSignup("open")
	w.auth.cfg.Mail = nil
	b := w.browser()
	_, opts := b.do("GET", "/auth/options", "")
	if opts["email_signup"] != false || opts["password_reset"] != false || opts["signup_open"] != true {
		t.Errorf("options without email: %v", opts)
	}
	if code, _ := b.do("POST", "/auth/signup", `{"email":"a@example.test"}`); code != http.StatusConflict {
		t.Errorf("sign-up without email: %d", code)
	}
	if code, _ := b.do("POST", "/auth/password/forgot", `{"email":"a@example.test"}`); code != http.StatusConflict {
		t.Errorf("reset without email: %d", code)
	}
}

func TestPasswordReset(t *testing.T) {
	w := newWorld(t)
	carol := w.person("carol")
	w.withPassword(carol, "carol's first password")
	b := w.browser()

	if code, _ := b.do("POST", "/auth/password/forgot", `{"email":"no-account-here@example.test"}`); code != http.StatusAccepted {
		t.Errorf("an unknown address: %d", code)
	}
	if _, n := w.mail.last("no-account-here@example.test"); n != 0 {
		t.Error("an address with no account got an email")
	}
	if code, _ := b.do("POST", "/auth/password/forgot", jsonOf(map[string]any{"email": carol.email})); code != http.StatusAccepted {
		t.Fatalf("forgot: %d", code)
	}
	m := w.mail.await(t, carol.email)
	page, token := tokenIn(t, m)
	if page != "reset" {
		t.Fatalf("the reset email links to %s", page)
	}
	if code, _ := b.do("POST", "/auth/signup/complete", jsonOf(map[string]any{"token": token, "name": "x", "password": "A-new-long-password-2"})); code != http.StatusGone {
		t.Errorf("a reset link used to make an account: %d", code)
	}
	code, out := b.do("POST", "/auth/password/reset", jsonOf(map[string]any{"token": token, "password": "Carol's-2nd-password"}))
	if code != http.StatusOK || out["status"] != "signed_in" {
		t.Fatalf("reset: %d %v", code, out)
	}
	if code, _ := w.browser().do("GET", "/me", ""); code == http.StatusOK {
		t.Error("a browser with no session is signed in")
	}
	// The session the person had before the reset is over.
	if code, _ := w.call(carol, "GET", "/me", ""); code != http.StatusUnauthorized {
		t.Errorf("an old session after a reset: %d", code)
	}
	if code, _ := w.browser().do("POST", "/auth/login", jsonOf(map[string]any{"email": carol.email, "password": "carol's first password"})); code != http.StatusUnauthorized {
		t.Errorf("the old password after a reset: %d", code)
	}
	if code, _ := w.browser().do("POST", "/auth/login", jsonOf(map[string]any{"email": carol.email, "password": "Carol's-2nd-password"})); code != http.StatusOK {
		t.Errorf("the new password: %d", code)
	}
	if code, _ := w.browser().do("POST", "/auth/password/reset", jsonOf(map[string]any{"token": token, "password": "A-third-password-3!"})); code != http.StatusGone {
		t.Errorf("a reset link used twice: %d", code)
	}
}

func TestTwoFactor(t *testing.T) {
	w := newWorld(t)
	dan := w.person("dan")
	w.withPassword(dan, "dan's password here")
	b := w.browser()
	signIn := func(b *browser) (int, map[string]any) {
		return b.do("POST", "/auth/login", jsonOf(map[string]any{"email": dan.email, "password": "dan's password here"}))
	}
	if _, out := signIn(b); out["status"] != "signed_in" {
		t.Fatal(out)
	}

	code, setup := b.do("POST", "/me/two-factor/setup", "")
	secret, _ := setup["secret"].(string)
	if code != http.StatusOK || secret == "" || !strings.HasPrefix(setup["qr_code"].(string), "data:image/png;base64,") {
		t.Fatalf("setup: %d %v", code, setup)
	}
	if code, _ := b.do("POST", "/me/two-factor/enable", `{"code":"000000"}`); code != http.StatusBadRequest {
		t.Errorf("a wrong code turned it on: %d", code)
	}
	now, _ := secure.TOTPCode(secret, secure.TOTPStep(time.Now()))
	code, codes := b.do("POST", "/me/two-factor/enable", jsonOf(map[string]any{"code": now}))
	if code != http.StatusOK || len(codes["codes"].([]any)) != 10 {
		t.Fatalf("enable: %d %v", code, codes)
	}
	recovery := codes["codes"].([]any)[0].(string)
	if _, m := b.do("GET", "/me/sign-in", ""); m["two_factor"] != true || m["recovery_codes_left"] != float64(10) || m["has_password"] != true {
		t.Errorf("sign-in methods: %v", m)
	}

	// Now the password alone does not sign in.
	b2 := w.browser()
	if _, out := signIn(b2); out["status"] != "two_factor" {
		t.Fatalf("after the password: %v", out)
	}
	if b2.signedInAs() != "" {
		t.Fatal("signed in without the code")
	}
	// The code used to turn it on does not work again.
	if code, _ := b2.do("POST", "/auth/two-factor", jsonOf(map[string]any{"code": now})); code != http.StatusUnauthorized {
		t.Errorf("a code used twice: %d", code)
	}
	// Five wrong codes end the step.
	for i := 0; i < 3; i++ {
		b2.do("POST", "/auth/two-factor", `{"code":"123456"}`)
	}
	if code, _ := b2.do("POST", "/auth/two-factor", `{"code":"123456"}`); code != http.StatusGone {
		t.Errorf("the fifth wrong code: %d", code)
	}
	// A recovery code works once.
	b3 := w.browser()
	signIn(b3)
	if code, _ := b3.do("POST", "/auth/two-factor", jsonOf(map[string]any{"code": strings.ToUpper(recovery)})); code != http.StatusOK || b3.signedInAs() != dan.id {
		t.Fatalf("a recovery code: %d", code)
	}
	b4 := w.browser()
	signIn(b4)
	if code, _ := b4.do("POST", "/auth/two-factor", jsonOf(map[string]any{"code": recovery})); code != http.StatusUnauthorized {
		t.Errorf("a recovery code used twice: %d", code)
	}
	// Another client gets the step as a challenge in the answer.
	_, out := w.browser().do("POST", "/auth/login", jsonOf(map[string]any{"email": dan.email, "password": "dan's password here", "session_token": true}))
	if out["status"] != "two_factor" || out["challenge"] == "" {
		t.Errorf("a token client's two-factor step: %v", out)
	}

	// Turning it off needs a code.
	if code, _ := b.do("POST", "/me/two-factor/disable", `{"code":"111111"}`); code != http.StatusBadRequest {
		t.Errorf("turned off with a wrong code: %d", code)
	}
	recovery2 := codes["codes"].([]any)[1].(string)
	if code, _ := b.do("POST", "/me/two-factor/disable", jsonOf(map[string]any{"code": recovery2})); code != http.StatusNoContent {
		t.Fatalf("disable with a recovery code: %d", code)
	}
	if _, out := signIn(w.browser()); out["status"] != "signed_in" {
		t.Errorf("after turning it off: %v", out)
	}
}

func TestChangePassword(t *testing.T) {
	w := newWorld(t)
	eve := w.person("eve")
	w.withPassword(eve, "eve's old password")
	b, other := w.browser(), w.browser()
	for _, br := range []*browser{b, other} {
		if code, _ := br.do("POST", "/auth/login", jsonOf(map[string]any{"email": eve.email, "password": "eve's old password"})); code != http.StatusOK {
			t.Fatal(code)
		}
	}
	if code, _ := b.do("PUT", "/me/password", `{"password":"A-brand-new-password-4"}`); code != http.StatusBadRequest {
		t.Errorf("changed without the current password: %d", code)
	}
	if code, _ := b.do("PUT", "/me/password", `{"current":"eve's old password","password":"A-brand-new-password-4"}`); code != http.StatusNoContent {
		t.Fatalf("change: %d", code)
	}
	if b.signedInAs() != eve.id {
		t.Error("the session that changed the password ended")
	}
	if other.signedInAs() != "" {
		t.Error("another session survived a password change")
	}
}

// Google's own rule for when its address can be taken as proven.
func TestGoogleAuthoritative(t *testing.T) {
	for _, c := range []struct {
		email    string
		verified bool
		hd       string
		want     bool
	}{
		{"someone@gmail.com", true, "", true},
		{"someone@company.test", true, "company.test", true}, // Google Workspace
		{"someone@outlook.test", true, "", false},            // a Google account made with another address
		{"someone@gmail.com", false, "", false},
		{"", true, "company.test", false},
	} {
		if got := googleAuthoritative(c.email, c.verified, c.hd); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestGoogleAdmission(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	known := w.person("known")
	sub := func() string { return fmt.Sprintf("g-%d", time.Now().UnixNano()) }

	// An address Google is not authoritative for joins no account by
	// itself: the person signs in with their password and connects Google.
	if _, code, _ := w.auth.admitGoogle(ctx, sub(), known.email, "Known", false); code != "connect" {
		t.Errorf("a non-authoritative Google address of an existing account: %q", code)
	}
	s := sub()
	id, code, err := w.auth.admitGoogle(ctx, s, known.email, "Known", true)
	if code != "" || id != known.id {
		t.Fatalf("an authoritative address of an existing account got %q %q %v", id, code, err)
	}
	// Connected now: found by the Google account id, whatever address it says.
	if id, code, _ := w.auth.admitGoogle(ctx, s, "changed@example.test", "", false); code != "" || id != known.id {
		t.Errorf("a connected Google account: %q %q", id, code)
	}
	w.setSignup("open")
	if _, code, _ := w.auth.admitGoogle(ctx, sub(), fmt.Sprintf("other-%d@example.test", time.Now().UnixNano()), "x", false); code != "unverified" {
		t.Errorf("a new account from a non-authoritative address: %q", code)
	}
	w.setSignup("closed")
	newcomer := fmt.Sprintf("g-new-%d@example.test", time.Now().UnixNano())
	if _, code, _ := w.auth.admitGoogle(ctx, sub(), newcomer, "New", true); code != "closed" {
		t.Errorf("a new Google account while closed: %q", code)
	}
	w.setSignup("open")
	id, code, err = w.auth.admitGoogle(ctx, sub(), newcomer, "New", true)
	if code != "" || err != nil {
		t.Fatalf("a new Google account while open: %q %v", code, err)
	}
	if found, _ := w.pii.UserByEmail(ctx, newcomer); found != id {
		t.Error("the Google account's address is not confirmed on the new account")
	}
	if l, _ := w.pii.Login(ctx, id); l.PasswordHash != "" || l.GoogleSubject == "" {
		t.Errorf("the new account's sign-in: %+v", l)
	}
}

// Connecting a Google account from Settings: only the person who started it
// can finish it, once, and a Google account belongs to one person.
func TestConnectGoogle(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	alice, mallory := w.person("alice"), w.person("mallory")
	sub := fmt.Sprintf("g-alice-%d", time.Now().UnixNano())

	state := secure.NewToken()
	w.auth.connects.start(state, alice.id)
	// Mallory's browser comes back with Alice's state: refused.
	if got := w.auth.finishConnect(ctx, state, mallory.id, "g-mallory", "m@gmail.com"); got != "failed" {
		t.Errorf("another session finished the connect: %q", got)
	}
	// The state was used up by that attempt.
	if got := w.auth.finishConnect(ctx, state, alice.id, sub, "alice.personal@gmail.com"); got != "failed" {
		t.Errorf("a state used twice: %q", got)
	}
	state = secure.NewToken()
	w.auth.connects.start(state, alice.id)
	if got := w.auth.finishConnect(ctx, state, alice.id, sub, "alice.personal@gmail.com"); got != "connected" {
		t.Fatalf("connect: %q", got)
	}
	// Any Google address works: Alice's own address stays as it was.
	if id, code, _ := w.auth.admitGoogle(ctx, sub, "alice.personal@gmail.com", "", true); code != "" || id != alice.id {
		t.Errorf("signing in with the connected Google account: %q %q", id, code)
	}
	if found, _ := w.pii.UserByEmail(ctx, alice.email); found != alice.id {
		t.Error("alice's own address changed")
	}
	// The same Google account cannot also be Mallory's.
	state = secure.NewToken()
	w.auth.connects.start(state, mallory.id)
	if got := w.auth.finishConnect(ctx, state, mallory.id, sub, "alice.personal@gmail.com"); got != "taken" {
		t.Errorf("a Google account connected to two people: %q", got)
	}

	// Settings shows it; disconnecting needs the password.
	_, m := w.callJSON(alice, "GET", "/me/sign-in", "")
	if m["google"] != true || m["google_email"] != "alice.personal@gmail.com" {
		t.Errorf("sign-in methods: %v", m)
	}
	if code, _ := w.call(alice, "POST", "/me/google/disconnect", `{"password":"x"}`); code != http.StatusBadRequest {
		t.Errorf("disconnect without having a password: %d", code)
	}
	w.withPassword(alice, "Alice-Pass-2026!")
	if code, _ := w.call(alice, "POST", "/me/google/disconnect", `{"password":"wrong"}`); code != http.StatusBadRequest {
		t.Errorf("disconnect with a wrong password: %d", code)
	}
	if code, _ := w.call(alice, "POST", "/me/google/disconnect", `{"password":"Alice-Pass-2026!"}`); code != http.StatusNoContent {
		t.Fatalf("disconnect: %d", code)
	}
	if _, m := w.callJSON(alice, "GET", "/me/sign-in", ""); m["google"] != false || m["google_email"] != "" {
		t.Errorf("after disconnecting: %v", m)
	}
	// Without Google set up on the platform there is nothing to connect.
	if code, _ := w.call(alice, "POST", "/me/google/connect", `{"password":"Alice-Pass-2026!"}`); code != http.StatusConflict {
		t.Errorf("connect with Google not set up: %d", code)
	}
}

func (w *world) callJSON(as person, method, path, body string) (int, map[string]any) {
	code, raw := w.call(as, method, path, body)
	out := map[string]any{}
	_ = json.Unmarshal([]byte(raw), &out)
	return code, out
}

// An address belongs to one account: a second account cannot take a
// confirmed address that is already someone's.
func TestAddressBelongsToOneAccount(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	victim := w.person("victim")
	_, err := CreateAccount(ctx, w.st, w.pii, store.Profile{Email: victim.email, Name: "impostor", EmailConfirmed: true}, false)
	if err != store.ErrTaken {
		t.Errorf("a second account with a taken address: %v", err)
	}
	other := w.person("other")
	if err := w.pii.SaveProfile(ctx, "test", other.id, store.Profile{Email: victim.email, Name: "x", EmailConfirmed: true}); err != store.ErrTaken {
		t.Errorf("an account changed to a taken address: %v", err)
	}
	// An unconfirmed address matches nothing.
	if err := w.pii.SaveProfile(ctx, "test", other.id, store.Profile{Email: victim.email, Name: "x"}); err != nil {
		t.Fatal(err)
	}
	if found, err := w.pii.UserByEmail(ctx, victim.email); err != nil || found != victim.id {
		t.Errorf("the address now finds %q (%v), want its real owner", found, err)
	}
}

// Whoever has the password can start one two-factor step after another; the
// wrong codes still count against the account.
func TestTwoFactorLimitPerAccount(t *testing.T) {
	w := newWorld(t)
	fay := w.person("fay")
	w.withPassword(fay, "Fay's-password-1")
	ctx := context.Background()
	if err := w.pii.StartTOTP(ctx, fay.id, secure.NewTOTPSecret()); err != nil {
		t.Fatal(err)
	}
	if err := w.pii.EnableTOTP(ctx, fay.id, nil); err != nil {
		t.Fatal(err)
	}
	last := 0
	for step := 0; step < 3; step++ {
		b := w.browser()
		if _, out := b.do("POST", "/auth/login", jsonOf(map[string]any{"email": fay.email, "password": "Fay's-password-1"})); out["status"] != "two_factor" {
			t.Fatalf("after the password: %v", out)
		}
		for i := 0; i < 4; i++ {
			last, _ = b.do("POST", "/auth/two-factor", `{"code":"000000"}`)
		}
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("wrong code 12 over three steps: %d", last)
	}
}

// Filling a limiter with new keys does not lift a lockout.
func TestLimiterKeepsLockouts(t *testing.T) {
	l := limiter{max: 2, per: time.Hour}
	l.hit("victim")
	l.hit("victim")
	for i := 0; i <= limiterKeys+1; i++ {
		l.hit(fmt.Sprint(i))
	}
	if !l.full("victim") {
		t.Error("the lockout was dropped to make room")
	}
	if n := len(l.hits); n > limiterKeys {
		t.Errorf("%d keys kept", n)
	}
}

// Where Google sends the person back stays on this site.
func TestSafeReturn(t *testing.T) {
	for in, want := range map[string]string{
		"/settings":          "/settings",
		"/projects/1?tab=a":  "/projects/1?tab=a",
		"//evil.example":     "/",
		"/\\evil.example":    "/",
		"/\t/evil.example":   "/",
		"/\n/evil.example":   "/",
		"https://evil.test":  "/",
		"/api/v1/auth/login": "/",
		"":                   "/",
	} {
		if got := safeReturn(in); got != want {
			t.Errorf("safeReturn(%q) = %q, want %q", in, got, want)
		}
	}
}

// The sign-in operations are served without the session check because they
// are under /auth/; every operation there must be one the contract marks as
// having no security, and the other way round.
func TestPublicOperationsAreTheAuthOnes(t *testing.T) {
	n := 0
	for _, op := range api.Operations() {
		under := strings.HasPrefix(op.Path, "/auth/")
		if under != op.Public {
			t.Errorf("%s %s: under /auth/ %v, security: [] %v", op.Method, op.Path, under, op.Public)
		}
		if op.Public {
			n++
		}
	}
	if n == 0 {
		t.Error("no public operations found: the spec parser no longer sees security: []")
	}
}

// Settings' summary, in one query, for an account with no sign-in record
// yet and for one with a password, two-factor and a Google account.
func TestSignInSummary(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	gil := w.person("gil")
	l, gmail, left, err := w.pii.SignInSummary(ctx, gil.id)
	if err != nil || l.PasswordHash != "" || l.TOTPOn || gmail != "" || left != 0 {
		t.Fatalf("no record: %+v %q %d %v", l, gmail, left, err)
	}
	if err := w.pii.SetPasswordHash(ctx, gil.id, secure.HashPassword("A-good-long-password-1")); err != nil {
		t.Fatal(err)
	}
	if err := w.pii.ConnectGoogle(ctx, gil.id, fmt.Sprintf("g-gil-%d", time.Now().UnixNano()), "gil@gmail.com"); err != nil {
		t.Fatal(err)
	}
	if err := w.pii.StartTOTP(ctx, gil.id, secure.NewTOTPSecret()); err != nil {
		t.Fatal(err)
	}
	if err := w.pii.EnableTOTP(ctx, gil.id, [][]byte{secure.HashRecoveryCode("a"), secure.HashRecoveryCode("b")}); err != nil {
		t.Fatal(err)
	}
	if err := w.pii.StartTOTP(ctx, gil.id, secure.NewTOTPSecret()); !errors.Is(err, store.ErrTaken) {
		t.Errorf("a new secret replaced one that is on: %v", err)
	}
	l, gmail, left, err = w.pii.SignInSummary(ctx, gil.id)
	if err != nil || l.PasswordHash == "" || !l.TOTPOn || l.TOTPPending || l.GoogleSubject == "" || gmail != "gil@gmail.com" || left != 2 {
		t.Fatalf("full record: %+v %q %d %v", l, gmail, left, err)
	}
}
