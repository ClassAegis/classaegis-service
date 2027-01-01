// SPDX-License-Identifier: AGPL-3.0-only
package legacyinstall

import (
	"encoding/json"
	"github.com/ClassAegis/classaegis-service/internal/platform"
	"os"
	"path/filepath"
)

type DeviceCredentials struct {
	DeviceSecret string `json:"deviceSecret"`
	MqttToken    string `json:"mqttToken"`
}

var serviceCredentialDir string

func credentialStorePath() string {
	if serviceCredentialDir != "" {
		return filepath.Join(serviceCredentialDir, "credentials.bin")
	}

	return filepath.Join(platform.DataDir(), "credentials.bin")
}

func persistCredentials(c DeviceCredentials) error {
	plain, err := json.Marshal(c)
	if err != nil {
		return err
	}
	sealed, err := protectCredentials(plain)
	if err != nil {
		return err
	}
	path := credentialStorePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readCredentials() (DeviceCredentials, error) {
	var out DeviceCredentials
	data, err := os.ReadFile(credentialStorePath())
	if err != nil {
		return out, err
	}
	plain, err := unprotectCredentials(data)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(plain, &out)
	return out, err
}
