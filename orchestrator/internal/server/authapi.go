package server

import (
	"net/http"

	"melechetai/api"
)

// The contract's sign-in operations (tag auth, no security). They are served
// without the session check (Handler), by Auth.

func (s *Server) AuthOptions(w http.ResponseWriter, r *http.Request)   { s.auth.Options(w, r) }
func (s *Server) AuthLogin(w http.ResponseWriter, r *http.Request)     { s.auth.Login(w, r) }
func (s *Server) AuthTwoFactor(w http.ResponseWriter, r *http.Request) { s.auth.TwoFactor(w, r) }
func (s *Server) AuthSignup(w http.ResponseWriter, r *http.Request)    { s.auth.Signup(w, r) }
func (s *Server) AuthLink(w http.ResponseWriter, r *http.Request)      { s.auth.Link(w, r) }
func (s *Server) AuthCompleteSignup(w http.ResponseWriter, r *http.Request) {
	s.auth.CompleteSignup(w, r)
}
func (s *Server) AuthForgotPassword(w http.ResponseWriter, r *http.Request) {
	s.auth.ForgotPassword(w, r)
}
func (s *Server) AuthResetPassword(w http.ResponseWriter, r *http.Request) {
	s.auth.ResetPassword(w, r)
}
func (s *Server) AuthLogout(w http.ResponseWriter, r *http.Request) { s.auth.Logout(w, r) }
func (s *Server) AuthGoogle(w http.ResponseWriter, r *http.Request, p api.AuthGoogleParams) {
	s.auth.Google(w, r, p)
}
func (s *Server) AuthGoogleCallback(w http.ResponseWriter, r *http.Request, p api.AuthGoogleCallbackParams) {
	s.auth.GoogleCallback(w, r, p)
}
