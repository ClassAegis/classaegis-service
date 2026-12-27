// SPDX-License-Identifier: AGPL-3.0-only
package remotedesktop

import "image"

// Capturer returns a compressed frame from the current interactive user session.
// The implementation is deliberately local-only; transport authorization belongs
// to Core/SP and is not part of this package.
type Capturer interface {
	Capture(width, quality int) ([]byte, image.Point, error)
}
