package api

import (
	"net/http"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/auth"
)

func init() { add((*Server).sessionRoutes) }

func (s *Server) sessionRoutes() handlers {
	return handlers{
		"signIn": func(c *call) (any, error) {
			in, err := read[apitypes.SignIn](c)
			if err != nil {
				return nil, err
			}
			cookie, who, err := s.Auth.SignIn(c.ctx(), in, c.from.address, cookieOf(c.r))
			return signedIn(c, cookie, who, err)
		},
		"signInDisplay": func(c *call) (any, error) {
			in, err := read[apitypes.DisplaySignIn](c)
			if err != nil {
				return nil, err
			}
			cookie, who, err := s.Auth.SignInDisplay(c.ctx(), in, c.from.address)
			return signedIn(c, cookie, who, err)
		},
		"getMe": func(c *call) (any, error) { return c.who.Me, nil },
		"signOut": func(c *call) (any, error) {
			if !c.who.Session() {
				return nil, nil // a token and root have no session
			}
			setCookie(c, "", time.Unix(1, 0))
			return nil, s.Auth.SignOut(c.ctx(), c.who)
		},
		"changePassword": func(c *call) (any, error) {
			in, err := read[apitypes.PasswordChange](c)
			if err != nil {
				return nil, err
			}
			return nil, s.Auth.ChangePassword(c.ctx(), c.who, c.from.address, in)
		},
	}
}

func signedIn(c *call, cookie string, who *auth.Identity, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	setCookie(c, cookie, who.Me.ExpiresAt)
	return who.Me, nil
}

// setCookie gives the browser its session, or takes it away. No script can read it, and no other site can send it.
func setCookie(c *call, value string, expires time.Time) {
	http.SetCookie(c.w, &http.Cookie{Name: cookieName, Value: value, Path: "/", Expires: expires, HttpOnly: true, Secure: c.from.secure, SameSite: http.SameSiteStrictMode})
}
