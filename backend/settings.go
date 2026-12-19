package main

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

const (
	settingSandbox     = "sandbox"
	settingSecurity    = "security"
	settingPreferences = "preferences"
)

// The settings of the web UI. Only timeoutMinutes, retentionHours, maskLogs and
// the paths change what the service does; the rest is kept for later.

type sandboxSettings struct {
	Image          string `json:"image"`
	TimeoutMinutes int    `json:"timeoutMinutes"`
	Concurrency    int    `json:"concurrency"`
	ReadOnlyRootfs bool   `json:"readOnlyRootfs"`
	Unprivileged   bool   `json:"unprivileged"`
	RetentionHours int    `json:"retentionHours"`
}

func defaultSandboxSettings(image string) sandboxSettings {
	return sandboxSettings{
		Image: image, TimeoutMinutes: 10, Concurrency: 3, ReadOnlyRootfs: true, Unprivileged: true, RetentionHours: 24,
	}
}

func (s sandboxSettings) validate() error {
	if !slices.Contains([]int{5, 10, 30}, s.TimeoutMinutes) || !slices.Contains([]int{1, 3}, s.Concurrency) ||
		!slices.Contains([]int{1, 24, 72}, s.RetentionHours) {
		return errors.New("a value is not one of the choices")
	}
	return nil
}

type securitySettings struct {
	MaskLogs        bool     `json:"maskLogs"`
	RestrictPaths   bool     `json:"restrictPaths"`
	ProtectBranches bool     `json:"protectBranches"`
	AllowedPaths    []string `json:"allowedPaths"`
	DeniedPaths     []string `json:"deniedPaths"`
	// What Claude Code may reach of the web. Both are off until turned on.
	WebSearch        bool                `json:"webSearch"`
	FetchDomains     []string            `json:"fetchDomains"`
	RepoFetchDomains map[string][]string `json:"repoFetchDomains,omitempty"`
}

// An empty list of allowed paths allows every path.
func defaultSecuritySettings() securitySettings {
	return securitySettings{
		MaskLogs: true, RestrictPaths: true, ProtectBranches: true,
		AllowedPaths: []string{}, DeniedPaths: []string{".github/**"},
		FetchDomains: []string{}, RepoFetchDomains: map[string][]string{},
	}
}

func (s securitySettings) validate() error {
	if s.AllowedPaths == nil || s.DeniedPaths == nil || s.FetchDomains == nil {
		return errors.New("the lists of paths and domains are required")
	}
	if len(s.FetchDomains) > 20 {
		return errors.New("too many domains")
	}
	for _, d := range s.FetchDomains {
		if len(d) > 253 || !domainName.MatchString(d) {
			return errors.New("not a domain name: " + d)
		}
	}
	for repo, domains := range s.RepoFetchDomains {
		if strings.TrimSpace(repo) == "" {
			return errors.New("empty repository name")
		}
		if len(domains) > 20 {
			return errors.New("too many domains")
		}
		for _, d := range domains {
			if len(d) > 253 || !domainName.MatchString(d) {
				return errors.New("not a domain name: " + d)
			}
		}
	}
	for _, list := range [][]string{s.AllowedPaths, s.DeniedPaths} {
		if len(list) > 50 {
			return errors.New("too many paths")
		}
		for _, p := range list {
			if p == "" || len(p) > 200 || strings.HasPrefix(p, "/") || slices.Contains(strings.Split(p, "/"), "..") {
				return errors.New("not a path of the repository: " + p)
			}
		}
	}
	return nil
}

type preferences struct {
	Language         string `json:"language"`
	Timezone         string `json:"timezone"`
	Theme            string `json:"theme"`
	NotifyAwaiting   bool   `json:"notifyAwaiting"`
	NotifyFailed     bool   `json:"notifyFailed"`
	NotifyCompleted  bool   `json:"notifyCompleted"`
	LogRetentionDays int    `json:"logRetentionDays"`
}

func defaultPreferences() preferences {
	return preferences{
		Language: "ja", Timezone: "Asia/Tokyo", Theme: "dark",
		NotifyAwaiting: true, NotifyFailed: true, LogRetentionDays: 30,
	}
}

func (p preferences) validate() error {
	if !slices.Contains([]string{"ja", "en"}, p.Language) || !slices.Contains([]string{"Asia/Tokyo", "UTC"}, p.Timezone) ||
		!slices.Contains([]string{"dark", "light"}, p.Theme) || !slices.Contains([]int{7, 30, 90}, p.LogRetentionDays) {
		return errors.New("a value is not one of the choices")
	}
	return nil
}

// domainName is a name of the public DNS: no address, port or wildcard.
var domainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)

// matchPath reports whether name matches pattern, in which ** stands for any
// directories and * for part of one name.
func matchPath(pattern, name string) bool {
	expr := regexp.QuoteMeta(pattern)
	expr = strings.NewReplacer(`\*\*/`, `(?:.*/)?`, `\*\*`, `.*`, `\*`, `[^/]*`, `\?`, `[^/]`).Replace(expr)
	return regexp.MustCompile("^" + expr + "$").MatchString(name)
}

var secretFile = regexp.MustCompile(`(?i)(^|/)(\.env(\..*)?|.*\.(pem|key|p12|pfx)|.*credentials.*|id_(rsa|ed25519|ecdsa)|\.netrc|\.npmrc)$`)

// checkPath says why a change of name may not become a pull request.
func (s securitySettings) checkPath(name string) error {
	lower := strings.ToLower(name)
	switch {
	case strings.HasPrefix(lower, ".github/workflows/"):
		return errors.New("a workflow of GitHub Actions may not be changed: " + name)
	case secretFile.MatchString(name):
		return errors.New("a file of secrets may not be changed: " + name)
	case !s.RestrictPaths:
		return nil
	}
	match := func(pattern string) bool { return matchPath(pattern, name) }
	if slices.ContainsFunc(s.DeniedPaths, match) {
		return errors.New("the path is denied: " + name)
	}
	if len(s.AllowedPaths) > 0 && !slices.ContainsFunc(s.AllowedPaths, match) {
		return errors.New("the path is not allowed: " + name)
	}
	return nil
}
