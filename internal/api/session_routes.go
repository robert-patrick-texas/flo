package api

import (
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
			return signedIn(s.Auth.SignIn(c.ctx(), in, c.from.address, secretOf(c.r)))
		},
		"signInDisplay": func(c *call) (any, error) {
			in, err := read[apitypes.DisplaySignIn](c)
			if err != nil {
				return nil, err
			}
			return signedIn(s.Auth.SignInDisplay(c.ctx(), in, c.from.address))
		},
		"getMe": func(c *call) (any, error) { return c.who.Me, nil },
		"signOut": func(c *call) (any, error) {
			if !c.who.Session() {
				return nil, nil // a token and root have no session
			}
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

func signedIn(secret string, who *auth.Identity, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return apitypes.SignedIn{Me: who.Me, Secret: secret}, nil
}
