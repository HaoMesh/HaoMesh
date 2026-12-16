// Package redact provides shared sanitizers for diagnostics and logs.
package redact

import "strings"

// Userinfo replaces credentials in a URL authority with "***" while keeping
// the scheme, host, port and path. It never returns more than the input and
// tolerates malformed URLs.
func Userinfo(s string) string {
	scheme := strings.Index(s, "://")
	if scheme < 0 {
		return s
	}
	head, tail := s[:scheme+3], s[scheme+3:]
	authority := tail
	if end := strings.IndexAny(tail, "/?#"); end >= 0 {
		authority = tail[:end]
	}
	at := strings.Index(authority, "@")
	if at < 0 {
		return s
	}
	return head + "***@" + tail[at+1:]
}
