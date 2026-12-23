package main

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/planckdotgg/planck/internal/ui"
	"github.com/planckdotgg/planck/pkg/discovery"
	"github.com/planckdotgg/planck/pkg/tailscale"
)

// quickKind is what Quick Connect text names.
type quickKind int

const (
	// quickAddress is an IP, or a host and port, to dial as typed.
	quickAddress quickKind = iota
	// quickName is a host's name or alias, or a Tailscale MagicDNS name.
	quickName
	// quickFingerprint is a host certificate's SHA-256, hex.
	quickFingerprint
	// quickShareLink is a planck.gg/j/ share link; text is its code.
	quickShareLink
)

// quickTarget is Quick Connect text, read: text is the address, the name,
// the lowercase fingerprint or the share code.
type quickTarget struct {
	kind quickKind
	text string
}

var errQuickEmpty = errors.New("type an address, a host's name, its fingerprint or a share link")

// parseQuickConnect reads what was typed in Quick Connect, trying in turn a
// share link, a fingerprint (64 hex digits, spaces, colons and dashes
// between groups allowed), an IP or host:port, and last a name.
func parseQuickConnect(s string) (quickTarget, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return quickTarget{}, errQuickEmpty
	}
	if code, ok := shareCode(s); ok {
		if code == "" || strings.Trim(code, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
			return quickTarget{}, errors.New("that share link has no code after planck.gg/j/")
		}
		return quickTarget{quickShareLink, code}, nil
	}
	if fp := strings.NewReplacer(" ", "", ":", "", "-", "").Replace(s); len(fp) == 64 && isHex(fp) {
		return quickTarget{quickFingerprint, strings.ToLower(fp)}, nil
	}
	if _, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return quickTarget{quickAddress, s}, nil
	}
	if host, port, err := net.SplitHostPort(s); err == nil && host != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return quickTarget{}, errors.New("the port after the colon must be 1 to 65535")
		}
		return quickTarget{quickAddress, s}, nil
	}
	if strings.ContainsAny(s, " /\\@") {
		return quickTarget{}, errors.New("that is not an address, a host's name, a fingerprint or a share link")
	}
	return quickTarget{quickName, strings.TrimSuffix(s, ".")}, nil
}

// shareCode is the code of a planck.gg/j/ link, with or without its
// scheme, and whether s is one.
func shareCode(s string) (string, bool) {
	for _, prefix := range []string{"https://", "http://", "www."} {
		s = trimPrefixFold(s, prefix)
	}
	rest := trimPrefixFold(s, "planck.gg/j/")
	if len(rest) == len(s) {
		return "", false
	}
	return strings.TrimSuffix(rest, "/"), true
}

func trimPrefixFold(s, prefix string) string {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):]
	}
	return s
}

func isHex(s string) bool {
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

// quickConnect turns what Connect was given into what resolveTarget
// takes: a host card's ID, or an address. A name matches a host's name or
// alias, then a tailnet peer's MagicDNS or machine name; a name with a dot
// that matches neither is dialed as a DNS name.
func (b *backend) quickConnect(target string) (string, error) {
	target = strings.TrimSpace(target)
	hosts := b.Hosts()
	if slices.ContainsFunc(hosts, func(h ui.HostInfo) bool { return h.ID == target }) {
		return target, nil
	}
	q, err := parseQuickConnect(target)
	if err != nil {
		return "", err
	}
	switch q.kind {
	case quickShareLink:
		return "", ui.ErrShareLink
	case quickAddress:
		return q.text, nil
	case quickFingerprint:
		for _, h := range hosts {
			if h.Fingerprint == q.text {
				return h.ID, nil
			}
		}
		return "", ui.ErrUnknownHost
	}
	var matches []quickMatch
	var pairedWithoutRoute string
	for _, h := range hosts {
		if strings.EqualFold(h.Name, q.text) || strings.EqualFold(h.AdvertisedName, q.text) {
			addr := cmp.Or(h.Address, h.LANAddress, h.TailscaleAddress)
			route := h.PathKind.String()
			if !h.Online {
				route = "offline"
				if ap, err := netip.ParseAddrPort(addr); err == nil {
					route = kindOf(ap.Addr()).String()
				}
			}
			matches = append(matches, quickMatch{h.ID, h.Name, route, addr})
			if h.Paired && h.TailscaleAddress == "" && kindOf(quickIP(h.Address)) == discovery.PathLANDirect {
				pairedWithoutRoute = h.ID
			}
		}
	}
	peers := magicDNS(b.finder.tailnetStatus(), q.text)
	for _, peer := range peers {
		ip := quickIP(peer.address)
		for _, h := range hosts {
			if ip.IsValid() && (ip == quickIP(h.Address) || ip == quickIP(h.TailscaleAddress)) {
				peer.id = h.ID
				break
			}
		}
		if peer.id == peer.address && len(peers) == 1 && len(matches) == 1 && pairedWithoutRoute != "" {
			peer.id = pairedWithoutRoute
		}
		if !slices.ContainsFunc(matches, func(m quickMatch) bool { return m.id == peer.id }) {
			matches = append(matches, peer)
		}
	}
	if len(matches) > 1 {
		return "", &ambiguousHostError{q.text, matches}
	}
	if len(matches) == 1 {
		return matches[0].id, nil
	}
	if strings.Contains(q.text, ".") {
		return q.text, nil
	}
	return "", ui.ErrUnknownHost
}

func quickIP(addr string) netip.Addr {
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		return ap.Addr().Unmap()
	}
	ip, _ := netip.ParseAddr(addr)
	return ip.Unmap()
}

type quickMatch struct{ id, name, route, address string }
type ambiguousHostError struct {
	name    string
	matches []quickMatch
}

func (e *ambiguousHostError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Several hosts match %q. Enter an address or host ID:", e.name)
	for _, m := range e.matches {
		fmt.Fprintf(&b, "\n%s (%s) · %s · %s", m.name, m.route, cmp.Or(m.address, "address unknown"), m.id)
	}
	return b.String()
}

func magicDNS(st *tailscale.Status, name string) []quickMatch {
	if st == nil {
		return nil
	}
	var matches []quickMatch
	for _, p := range st.Peers {
		dns := strings.TrimSuffix(p.DNSName, ".")
		label, _, _ := strings.Cut(dns, ".")
		if len(p.TailscaleIPs) == 0 || !(strings.EqualFold(dns, name) || strings.EqualFold(label, name) || strings.EqualFold(p.HostName, name)) {
			continue
		}
		ip := p.TailscaleIPs[0]
		for _, candidate := range p.TailscaleIPs {
			if candidate.Is4() {
				ip = candidate
				break
			}
		}
		addr := withDefaultPort(ip.String())
		matches = append(matches, quickMatch{addr, cmp.Or(p.HostName, dns), "Tailscale", addr})
	}
	return matches
}
