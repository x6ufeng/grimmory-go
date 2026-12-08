package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

func isDisallowedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func validateSafeTarget(ctx context.Context, rawURL string, allowLoopback bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, errors.New("invalid URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("only http and https URLs are allowed")
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("missing host")
	}
	if !allowLoopback {
		if ip := net.ParseIP(host); ip != nil {
			if isDisallowedIP(ip) {
				return nil, errors.New("disallowed target IP")
			}
		} else {
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, errors.New("failed to resolve host")
			}
			for _, addr := range ips {
				if isDisallowedIP(addr.IP) {
					return nil, errors.New("disallowed target IP")
				}
			}
		}
	}
	return u, nil
}

func (s *Server) fetchSafeURL(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	allowLoopback := false
	if _, err := validateSafeTarget(ctx, rawURL, allowLoopback); err != nil {
		return nil, err
	}
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if !allowLoopback && isDisallowedIP(ip) {
				return fmt.Errorf("disallowed IP %s", host)
			}
			return nil
		},
	}
	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			DialContext: dialer.DialContext,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if _, err := validateSafeTarget(req.Context(), req.URL.String(), allowLoopback); err != nil {
				return err
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("upstream HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}
