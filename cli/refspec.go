package main

import "strings"

// fetchSource finds which advertised ref fills destination, by the refspecs of
// remote.<r>.fetch. The status is 0 (that ref), 2 (it is missing; returns its
// name), 3 (excluded), 4 (ambiguous) or 5 (no mapping and no fallback).
func fetchSource(specs []string, advertised map[string]string, destination, fallback string) (string, int) {
	has := func(name string) bool { _, ok := advertised[name]; return ok }
	exact := func(name string) string {
		switch {
		case name == "":
			return "HEAD"
		case isOID(name), has(name):
			return name
		}
		for _, prefix := range []string{"refs/", "refs/tags/", "refs/heads/", "refs/remotes/"} {
			if has(prefix + name) {
				return prefix + name
			}
		}
		if has("refs/remotes/" + name + "/HEAD") {
			return "refs/remotes/" + name + "/HEAD"
		}
		if name == "HEAD" || strings.HasPrefix(name, "refs/") {
			return name
		}
		for _, ns := range []string{"heads/", "tags/", "remotes/"} {
			if strings.HasPrefix(name, ns) {
				return "refs/" + name
			}
		}
		return "refs/heads/" + name
	}
	var excluded []string
	candidates := map[string]bool{}
	mapped := false
	for _, spec := range specs {
		if rule, ok := strings.CutPrefix(spec, "^"); ok {
			if !strings.Contains(rule, "*") {
				rule = exact(rule)
			}
			excluded = append(excluded, rule)
			continue
		}
		spec = strings.TrimPrefix(spec, "+")
		parts := strings.Split(spec, ":")
		if len(parts) != 2 || !refAccepts(parts[1], destination) {
			continue
		}
		source := parts[0]
		if star := strings.Index(parts[1], "*"); star >= 0 {
			// awk: substr(destination, star, length(destination) - length(dst) + 1)
			stem := destination[star : star+len(destination)-len(parts[1])+1]
			i := strings.Index(source, "*")
			if i < 0 {
				source = stem + source
			} else {
				source = source[:i] + stem + source[i+1:]
			}
		} else {
			source = exact(source)
		}
		candidates[source] = true
		mapped = true
	}
	if !mapped {
		if fallback == "" {
			return "", 5
		}
		candidates[fallback] = true
	}
	live, missing := "", ""
	lives, excludedLive := 0, false
	for source := range candidates {
		present := has(source) || isOID(source)
		out := false
		for _, rule := range excluded {
			if refAccepts(rule, source) {
				out = true
				break
			}
		}
		switch {
		case out:
			if present {
				excludedLive = true
			}
		case present:
			live = source
			lives++
		case missing == "" || source < missing:
			missing = source
		}
	}
	switch {
	case lives > 1:
		return "", 4
	case lives == 1:
		return live, 0
	case missing == "" || excludedLive:
		return "", 3
	}
	return missing, 2
}

// refAccepts matches a pattern that has one wildcard.
func refAccepts(pattern, ref string) bool {
	star := strings.Index(pattern, "*")
	if star < 0 {
		return ref == pattern
	}
	prefix, suffix := pattern[:star], pattern[star+1:]
	return len(ref) >= len(prefix)+len(suffix) && strings.HasPrefix(ref, prefix) && strings.HasSuffix(ref, suffix)
}

// isOID: 40 or 64 hexadecimal digits.
func isOID(name string) bool {
	if len(name) != 40 && len(name) != 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}
