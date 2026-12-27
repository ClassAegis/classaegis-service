// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package core

import "errors"

func protectCredentials([]byte) ([]byte, error) {
	return nil, errors.New("credential protection is only implemented on Windows")
}
func unprotectCredentials([]byte) ([]byte, error) {
	return nil, errors.New("credential protection is only implemented on Windows")
}
