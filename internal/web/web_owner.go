package web

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ownerWebGate verifies the identity the ALB in front of the site signed.
type ownerWebGate struct {
	host string
	alb  *ALBOwner
}

func newOwnerWebGate(site, alb string) (*ownerWebGate, error) {
	u, err := url.Parse(site)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("web-owner-albを使うには、ご本人だけがログインできるHTTPSのsiteを指定してください")
	}
	var config ALBOwnerConfig
	if err := json.Unmarshal([]byte(alb), &config); err != nil {
		return nil, errors.New("web-owner-albに署名者、クライアントID、発行元、本人のメールアドレスを指定してください")
	}
	owner, err := NewALBOwner(config)
	if err != nil {
		return nil, err
	}
	return &ownerWebGate{host: u.Host, alb: owner}, nil
}

// Loopback owner access is for a server listening on this machine only.
// An HTTP request can arrive from loopback through a cluster port-forward
// as well, so the configured listener and site must be local.
func loopbackOwnerSite(addr, site string) bool {
	if !loopbackHost(addr) {
		return false
	}
	if site == "" {
		return true
	}
	u, err := url.Parse(site)
	return err == nil && u.Scheme == "http" && u.User == nil && loopbackHost(u.Host)
}

func loopbackHost(authority string) bool {
	host := (&url.URL{Host: authority}).Hostname()
	return strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") || net.ParseIP(host).IsLoopback()
}

func (s *Server) verifyWebOwner(w http.ResponseWriter, r *http.Request) (owner, proceed bool) {
	if s.loopbackOwner && loopbackPeer(r) && loopbackHost(r.Host) {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			s.fail(w, http.StatusForbidden, crossSiteMessage)
			return false, false
		}
		return true, true
	}
	g := s.ownerWebGate
	if g == nil || r.Host != g.host {
		return false, true
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "https://"+g.host {
		s.fail(w, http.StatusForbidden, crossSiteMessage)
		return false, false
	}
	return g.alb.Verify(r), true
}
