package server

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"

	"rsc.io/qr"

	"melechetai/api"
	"melechetai/internal/secure"
	"melechetai/internal/store"
)

// How a signed-in person signs in: password, two-factor, Google.

func (s *Server) GetSignIn(w http.ResponseWriter, r *http.Request) {
	ctx, me := r.Context(), userOf(r)
	login, googleEmail, left, err := s.pii.SignInSummary(ctx, me)
	if err != nil {
		fail(w, err)
		return
	}
	var email string
	if p, err := s.pii.Profile(ctx, "api:sign-in", me); err == nil {
		email = p.Email
	}
	writeJSON(w, http.StatusOK, api.SignInMethods{Email: email, HasPassword: login.PasswordHash != "", Google: login.GoogleSubject != "",
		GoogleAvailable: s.auth.googleReady(), GoogleEmail: &googleEmail, TwoFactor: login.TOTPOn, RecoveryCodesLeft: left})
}

// tooManyCodes holds a signed-in person to the same limit on guesses as
// sign-in: a stolen session must not be a way to guess a password or code.
func (s *Server) tooManyCodes(w http.ResponseWriter, userID string) bool {
	if s.auth.codeFails.full(userID) {
		w.Header().Set("Retry-After", "900")
		writeError(w, http.StatusTooManyRequests, "Too many wrong tries. Try again in 15 minutes.")
		return true
	}
	return false
}

func (s *Server) SetPassword(w http.ResponseWriter, r *http.Request) {
	in, ok := decode[api.PasswordChange](w, r)
	if !ok {
		return
	}
	ctx, me := r.Context(), userOf(r)
	if s.tooManyCodes(w, me) {
		return
	}
	if refusePassword(w, in.Password) {
		return
	}
	login, err := s.pii.Login(ctx, me)
	if err != nil {
		fail(w, err)
		return
	}
	if login.PasswordHash != "" {
		if in.Current == nil || !secure.CheckPassword(login.PasswordHash, *in.Current) {
			s.auth.codeFails.hit(me)
			writeError(w, http.StatusBadRequest, "Your current password is not right.")
			return
		}
	}
	if err := s.pii.SetPasswordHash(ctx, me, secure.HashPassword(in.Password)); err != nil {
		fail(w, err)
		return
	}
	// Whoever else was signed in as this person is not any more.
	if err := s.st.Q().DeleteSessionsOf(ctx, me, sessionHash(r)); err != nil {
		fail(w, err)
		return
	}
	_ = s.pii.ForgetEmailLinks(ctx, me)
	slog.Info("password changed", "user", me)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) StartTwoFactor(w http.ResponseWriter, r *http.Request) {
	ctx, me := r.Context(), userOf(r)
	secret := secure.NewTOTPSecret()
	if err := s.pii.StartTOTP(ctx, me, secret); errors.Is(err, store.ErrTaken) {
		writeError(w, http.StatusConflict, "Two-factor sign-in is already on. Turn it off first to use another app.")
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	account := "account"
	if p, err := s.pii.Profile(ctx, "api:two-factor", me); err == nil && p.Email != "" {
		account = p.Email
	}
	uri := secure.TOTPURI(secret, appName, account)
	code, err := qr.Encode(uri, qr.M)
	if err != nil {
		fail(w, err)
		return
	}
	code.Scale = 6
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, api.TwoFactorSetup{Secret: secret, Uri: uri,
		QrCode: "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())})
}

// code checks a code for a signed-in person and counts a wrong one.
func (s *Server) code(w http.ResponseWriter, r *http.Request, recovery bool) bool {
	in, ok := decode[api.TwoFactorCode](w, r)
	if !ok {
		return false
	}
	me := userOf(r)
	if s.tooManyCodes(w, me) {
		return false
	}
	ok, err := s.auth.checkCode(r.Context(), me, in.Code, recovery)
	if err != nil {
		fail(w, err)
		return false
	}
	if !ok {
		s.auth.codeFails.hit(me)
		writeError(w, http.StatusBadRequest, msgWrongCode)
		return false
	}
	return true
}

func (s *Server) newCodes(ctx context.Context, userID string, enable bool) ([]string, error) {
	codes := secure.NewRecoveryCodes(10)
	hashes := make([][]byte, len(codes))
	for i, c := range codes {
		hashes[i] = secure.HashRecoveryCode(c)
	}
	if enable {
		return codes, s.pii.EnableTOTP(ctx, userID, hashes)
	}
	return codes, s.pii.ReplaceRecoveryCodes(ctx, userID, hashes)
}

func (s *Server) EnableTwoFactor(w http.ResponseWriter, r *http.Request) {
	ctx, me := r.Context(), userOf(r)
	login, err := s.pii.Login(ctx, me)
	if err == nil && !login.TOTPPending {
		writeError(w, http.StatusBadRequest, "Start setting up two-factor sign-in first.")
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	if !s.code(w, r, false) {
		return
	}
	codes, err := s.newCodes(ctx, me, true)
	if err != nil {
		fail(w, err)
		return
	}
	slog.Info("two-factor sign-in on", "user", me)
	writeJSON(w, http.StatusOK, api.RecoveryCodes{Codes: codes})
}

func (s *Server) twoFactorOn(w http.ResponseWriter, r *http.Request) bool {
	login, err := s.pii.Login(r.Context(), userOf(r))
	if err == nil && !login.TOTPOn {
		writeError(w, http.StatusBadRequest, "Two-factor sign-in is not on.")
		return false
	} else if err != nil {
		fail(w, err)
		return false
	}
	return true
}

func (s *Server) DisableTwoFactor(w http.ResponseWriter, r *http.Request) {
	if !s.twoFactorOn(w, r) || !s.code(w, r, true) {
		return
	}
	if err := s.pii.DisableTOTP(r.Context(), userOf(r)); err != nil {
		fail(w, err)
		return
	}
	slog.Info("two-factor sign-in off", "user", userOf(r))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) NewRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	if !s.twoFactorOn(w, r) || !s.code(w, r, false) {
		return
	}
	codes, err := s.newCodes(r.Context(), userOf(r), false)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.RecoveryCodes{Codes: codes})
}

// SendTestEmail lets the admin check the email settings.
func (s *Server) SendTestEmail(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	if !s.auth.emailReady() {
		writeError(w, http.StatusConflict, "No mail server is set. Set SMTP_HOST and the other SMTP_ settings in .env, then restart the orchestrator.")
		return
	}
	p, err := s.pii.Profile(r.Context(), "api:test-email", userOf(r))
	if err != nil || p.Email == "" {
		writeError(w, http.StatusConflict, "Your account has no email address to send to.")
		return
	}
	if err := s.auth.cfg.Mail.Send(r.Context(), p.Email, appName+" test email",
		"This is a test from "+s.auth.cfg.PublicURL+". Email works: people can now get the links to create an account and to choose a new password.\n"); err != nil {
		slog.Warn("test email failed", "err", err)
		writeError(w, http.StatusBadGateway, "The email was not sent: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// passwordProves proves a signed-in person is who they say before something
// that changes how they sign in. A wrong one counts toward their limit.
func (s *Server) passwordProves(w http.ResponseWriter, r *http.Request) (store.Login, bool) {
	in, ok := decode[api.PasswordCheck](w, r)
	if !ok {
		return store.Login{}, false
	}
	me := userOf(r)
	if s.tooManyCodes(w, me) {
		return store.Login{}, false
	}
	login, err := s.pii.Login(r.Context(), me)
	if err != nil {
		fail(w, err)
		return login, false
	}
	if login.PasswordHash == "" {
		writeError(w, http.StatusBadRequest, "Choose a password first: it proves this account is yours, and keeps a way to sign in without Google.")
		return login, false
	}
	if !secure.CheckPassword(login.PasswordHash, in.Password) {
		s.auth.codeFails.hit(me)
		writeError(w, http.StatusBadRequest, "Your password is not right.")
		return login, false
	}
	return login, true
}

func (s *Server) ConnectGoogle(w http.ResponseWriter, r *http.Request) {
	if !s.auth.googleReady() {
		writeError(w, http.StatusConflict, "Sign in with Google is not set up on this platform.")
		return
	}
	login, ok := s.passwordProves(w, r)
	if !ok {
		return
	}
	if login.GoogleSubject != "" {
		writeError(w, http.StatusConflict, "A Google account is already connected. Disconnect it first to connect another.")
		return
	}
	url, err := s.auth.StartConnect(r.Context(), w, userOf(r))
	if err != nil {
		slog.Error("Google not reachable", "err", err)
		writeError(w, http.StatusBadGateway, "Google could not be reached. Try again in a moment.")
		return
	}
	writeJSON(w, http.StatusOK, api.Redirect{Url: url})
}

func (s *Server) DisconnectGoogle(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.passwordProves(w, r); !ok {
		return
	}
	if err := s.pii.DisconnectGoogle(r.Context(), userOf(r)); err != nil {
		fail(w, err)
		return
	}
	slog.Info("Google account disconnected", "user", userOf(r))
	w.WriteHeader(http.StatusNoContent)
}
