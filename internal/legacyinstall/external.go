// SPDX-License-Identifier: AGPL-3.0-only
package legacyinstall

import "regexp"

var externalToken = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)

func validExternalToken(value string) bool { return externalToken.MatchString(value) }
