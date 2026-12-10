package main

import (
	"errors"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const (
	callbackPath  = "/auth/vnf/callback"
	authorizePath = "/api/yanqi_authorize.php"
	tokenPath     = "/api/yanqi_token.php"
)

type config struct {
	address       string
	databasePath  string
	publicOrigin  string
	issuer        string
	clientID      string
	clientSecret  string
	embeddedLogin bool
}

var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func loadConfig() (config, error) {
	cfg := config{
		address:      envOr("YANQI_ADDR", "127.0.0.1:8091"),
		databasePath: envOr("YANQI_DB_PATH", "var/yanqi.sqlite"),
		publicOrigin: strings.TrimRight(envOr("YANQI_PUBLIC_ORIGIN", "http://127.0.0.1:8091"), "/"),
		issuer:       strings.TrimRight(envOr("YANQI_VNF_ISSUER", ""), "/"),
		clientID:     envOr("YANQI_CLIENT_ID", ""),
		clientSecret: os.Getenv("YANQI_CLIENT_SECRET"),
	}
	if !validOrigin(cfg.publicOrigin) {
		return config{}, errors.New("YANQI_PUBLIC_ORIGIN must be an HTTPS origin or a local loopback origin")
	}
	if !validOrigin(cfg.issuer) {
		return config{}, errors.New("YANQI_VNF_ISSUER must be the VNF HTTPS origin or a local loopback origin")
	}
	if cfg.publicOrigin == cfg.issuer {
		return config{}, errors.New("YANQI_VNF_ISSUER and YANQI_PUBLIC_ORIGIN must use different origins")
	}
	if !clientIDPattern.MatchString(cfg.clientID) || len(cfg.clientSecret) < 32 {
		return config{}, errors.New("configure YANQI_CLIENT_ID and a random YANQI_CLIENT_SECRET of at least 32 bytes")
	}
	embedded, err := strconv.ParseBool(envOr("YANQI_EMBEDDED_LOGIN", strconv.FormatBool(strings.HasPrefix(cfg.publicOrigin, "http://"))))
	if err != nil {
		return config{}, errors.New("YANQI_EMBEDDED_LOGIN must be true or false")
	}
	cfg.embeddedLogin = embedded
	return cfg, nil
}

func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || u.String() != raw {
		return false
	}
	loopback := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	return u.Scheme == "https" || (u.Scheme == "http" && loopback)
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
