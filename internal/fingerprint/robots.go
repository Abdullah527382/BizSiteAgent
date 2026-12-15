package fingerprint

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

type robotRule struct {
	allow   bool
	pattern string
}

type robotGroup struct {
	agents []string
	rules  []robotRule
	delay  bool
}

func robotsAllowed(body string, target *url.URL) (bool, error) {
	var groups []robotGroup
	var group *robotGroup
	hasDirectives := false
	directives := 0
	for _, line := range strings.Split(strings.TrimPrefix(body, "\ufeff"), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			continue
		}
		directives++
		if directives > 2048 || len(line) > 4096 {
			return false, fmt.Errorf("robots.txt exceeds directive limits")
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			return false, fmt.Errorf("malformed directive")
		}
		key, value := strings.ToLower(strings.TrimSpace(parts[0])), strings.TrimSpace(parts[1])
		switch key {
		case "user-agent":
			if value == "" {
				return false, fmt.Errorf("empty user-agent")
			}
			if group == nil || hasDirectives {
				groups = append(groups, robotGroup{})
				group = &groups[len(groups)-1]
				hasDirectives = false
			}
			group.agents = append(group.agents, strings.ToLower(value))
		case "allow", "disallow", "crawl-delay":
			if group == nil {
				return false, fmt.Errorf("directive without user-agent")
			}
			hasDirectives = true
			if key == "crawl-delay" {
				group.delay = value != "" && value != "0"
			} else if value != "" {
				normalized, err := normalizeRobot(value)
				if err != nil {
					return false, err
				}
				group.rules = append(group.rules, robotRule{allow: key == "allow", pattern: normalized})
			}
		}
	}
	// Specific matching groups replace wildcard groups, and equal groups combine.
	bestAgent := 0
	for _, g := range groups {
		for _, agent := range g.agents {
			if agent != "*" && strings.Contains(strings.ToLower(inspectorAgent), agent) && len(agent) > bestAgent {
				bestAgent = len(agent)
			}
		}
	}
	path := target.EscapedPath()
	if path == "" {
		path = "/"
	}
	if target.RawQuery != "" {
		path += "?" + target.RawQuery
	}
	path, err := normalizeRobot(path)
	if err != nil {
		return false, err
	}
	best, allowed := -1, true
	for _, g := range groups {
		match := false
		for _, agent := range g.agents {
			if bestAgent == 0 && agent == "*" || bestAgent > 0 && len(agent) == bestAgent && strings.Contains(strings.ToLower(inspectorAgent), agent) {
				match = true
			}
		}
		if !match {
			continue
		}
		if g.delay {
			return false, fmt.Errorf("crawl-delay is not supported")
		}
		for _, rule := range g.rules {
			pattern := rule.pattern
			anchored := strings.HasSuffix(pattern, "$")
			if anchored {
				pattern = strings.TrimSuffix(pattern, "$")
			}
			pieces := strings.Split(pattern, "*")
			for j := range pieces {
				pieces[j] = regexp.QuoteMeta(pieces[j])
			}
			expr := "^" + strings.Join(pieces, ".*")
			if anchored {
				expr += "$"
			}
			matched, err := regexp.MatchString(expr, path)
			if err != nil {
				return false, err
			}
			length := len(strings.ReplaceAll(pattern, "*", ""))
			if matched && (length > best || length == best && rule.allow) {
				best, allowed = length, rule.allow
			}
		}
	}
	return allowed, nil
}

func normalizeRobot(s string) (string, error) {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for j := 0; j < len(s); j++ {
		c := s[j]
		if c == '%' {
			if j+2 >= len(s) {
				return "", fmt.Errorf("invalid percent escape")
			}
			v, err := url.QueryUnescape(s[j : j+3])
			if err != nil {
				return "", fmt.Errorf("invalid percent escape")
			}
			c = v[0]
			j += 2
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", rune(c))) {
				b.WriteByte('%')
				b.WriteByte(hex[c>>4])
				b.WriteByte(hex[c&15])
				continue
			}
		} else if c >= 128 {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
			continue
		}
		b.WriteByte(c)
	}
	return b.String(), nil
}
