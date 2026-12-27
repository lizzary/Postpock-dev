package httpapi

import (
	"net/http"
	"net/netip"

	"postpock/internal/access"
)

const cookieName = "postpock_session"

func sessionID(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func setSession(w http.ResponseWriter, token string) {
	// A login, password change or lock supersedes the sliding renewal.
	w.Header().Del("Set-Cookie")
	age := 30 * 24 * 60 * 60
	if token == "" {
		age = -1
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: age, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func remoteIP(r *http.Request) netip.Addr {
	addr, _ := netip.ParseAddrPort(r.RemoteAddr)
	return addr.Addr().Unmap()
}

type accessStatus struct {
	access.State
	Local     bool      `json:"local"`
	Addresses []Address `json:"addresses"`
}

func (a *API) status(r *http.Request, token string) accessStatus {
	network := a.network.Load()
	ip := remoteIP(r)
	return accessStatus{a.Access.State(token), ip.IsLoopback() || network.ips[ip], network.addresses}
}

func (a *API) getAccess(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.status(r, sessionID(r)), nil
}

func (a *API) login(w http.ResponseWriter, r *http.Request) (any, error) {
	var password *string
	if err := object(w, r, map[string]any{"password": &password}); err != nil {
		return nil, err
	}
	if password == nil {
		return nil, invalid("password")
	}
	token, err := a.Access.Login(sessionID(r), remoteIP(r).String(), *password)
	if err != nil {
		return nil, err
	}
	setSession(w, token)
	return a.status(r, token), nil
}

func (a *API) lock(w http.ResponseWriter, r *http.Request) (any, error) {
	if r.ContentLength != 0 {
		if err := object(w, r, nil); err != nil {
			return nil, err
		}
	}
	a.Access.Lock(sessionID(r))
	setSession(w, "")
	return a.status(r, ""), nil
}

func (a *API) password(w http.ResponseWriter, r *http.Request) (any, error) {
	var current string
	var password *string
	if err := object(w, r, map[string]any{"password": &password, "currentPassword": &current}); err != nil {
		return nil, err
	}
	if password == nil {
		return nil, invalid("password")
	}
	token, err := a.Access.SetPassword(sessionID(r), remoteIP(r).String(), current, *password)
	if err != nil {
		return nil, err
	}
	setSession(w, token)
	return a.status(r, token), nil
}

func (a *API) toggle(change func(*string, bool) error) endpoint {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		var enabled *bool
		if err := object(w, r, map[string]any{"enabled": &enabled}); err != nil {
			return nil, err
		}
		if enabled == nil {
			return nil, invalid("enabled")
		}
		token := sessionID(r)
		if err := change(&token, *enabled); err != nil {
			return nil, err
		}
		return a.getAccess(w, r)
	}
}

func (a *API) setup(w http.ResponseWriter, r *http.Request) (any, error) {
	var password string
	var server, mcp bool
	if err := object(w, r, map[string]any{"password": &password, "serverEnabled": &server, "mcpEnabled": &mcp}); err != nil {
		return nil, err
	}
	token, err := a.Access.Setup(sessionID(r), password, server, mcp)
	if err != nil {
		return nil, err
	}
	setSession(w, token)
	return a.status(r, token), nil
}
