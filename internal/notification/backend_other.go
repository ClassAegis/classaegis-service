// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package notification

import "fmt"

type unsupported struct{}

func NewBackend() Backend { return unsupported{} }
func (unsupported) Start(Spec, func(string)) (func() error, error) {
	return nil, fmt.Errorf("desktop announcements require an interactive Windows session")
}
