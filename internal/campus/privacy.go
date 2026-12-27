// SPDX-License-Identifier: AGPL-3.0-only
package campus

import "regexp"

var secret = regexp.MustCompile("(?im)([\"']?(?:authorization|(?:set-)?cookie|[a-z_]*(?:token|password|secret|api[_-]?key))[\"']?\\s*[:=]\\s*)(?:\"[^\"\\r\\n]*\"|'[^'\\r\\n]*'|[^\\r\\n,}&]+)")
var bearer = regexp.MustCompile("(?i)\\b(Bearer|Basic)\\s+[A-Za-z0-9+/_.=-]+")
var query = regexp.MustCompile("(?i)([?&](?:token|password|secret|key|access_token|refresh_token)=)[^&\\s]+")

func Redact(value string) string {
	value = secret.ReplaceAllString(value, "1[REDACTED]")
	value = bearer.ReplaceAllString(value, "1 [REDACTED]")
	return query.ReplaceAllString(value, "1[REDACTED]")
}
