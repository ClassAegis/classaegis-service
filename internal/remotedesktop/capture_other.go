// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package remotedesktop

import (
	"errors"
	"image"
)

var ErrUnsupported = errors.New("desktop capture requires Windows")

type WindowsCapturer struct{}

func NewCapturer() *WindowsCapturer { return &WindowsCapturer{} }

func (*WindowsCapturer) Capture(int, int) ([]byte, image.Point, error) {
	return nil, image.Point{}, ErrUnsupported
}
