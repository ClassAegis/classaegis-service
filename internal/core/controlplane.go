// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	ProtocolVersion = "0.1"
	AgentVersion    = ipc.ComponentVersion
)

var ErrVersionUnsupported = errors.New("protocol version unsupported")

type controlPlaneHTTPError struct {
	Status int
	Body   string
}

func (e *controlPlaneHTTPError) Error() string {
	return fmt.Sprintf("control plane returned HTTP %d: %s", e.Status, e.Body)
}

type VersionCheckResponse struct {
	ProtocolVersion string   `json:"protocolVersion"`
	MinAgentVersion string   `json:"minAgentVersion"`
	LatestVersion   string   `json:"latestVersion"`
	UpgradeURL      string   `json:"upgradeUrl"`
	Required        bool     `json:"required"`
	Capabilities    []string `json:"capabilities"`
}

type ActivateRequest struct {
	SchoolCode      string `json:"schoolCode"`
	SN              string `json:"sn"`
	ActivationCode  string `json:"activationCode"`
	ProtocolVersion string `json:"protocolVersion"`
	AgentVersion    string `json:"agentVersion"`
}

type ActivateResponse struct {
	DeviceSecret    string `json:"deviceSecret"`
	MqttToken       string `json:"mqttToken"`
	ProtocolVersion string `json:"protocolVersion"`
	AgentVersion    string `json:"agentVersion"`
}

type RotateCredentialsResponse struct {
	DeviceSecret string `json:"deviceSecret"`
	MqttToken    string `json:"mqttToken"`
	ExpiresAt    string `json:"expiresAt"`
}

func (a *Agent) CheckVersion(ctx context.Context) (*VersionCheckResponse, error) {
	if a.cfg.Agent.VersionURL == "" {
		return nil, fmt.Errorf("version_url is not configured")
	}
	endpoint, err := url.Parse(a.cfg.Agent.VersionURL)
	if err != nil {
		return nil, err
	}
	query := endpoint.Query()
	query.Set("protocolVersion", ProtocolVersion)
	query.Set("agentVersion", AgentVersion)
	endpoint.RawQuery = query.Encode()
	var out VersionCheckResponse
	if err := a.controlRequest(ctx, http.MethodGet, endpoint.String(), nil, "", &out); err != nil {
		var statusErr *controlPlaneHTTPError
		if errors.As(err, &statusErr) && statusErr.Status == http.StatusConflict {
			return nil, fmt.Errorf("%w: %v", ErrVersionUnsupported, err)
		}
		return nil, err
	}
	if out.ProtocolVersion != "" && out.ProtocolVersion != ProtocolVersion {
		return &out, fmt.Errorf("unsupported protocol version %s", out.ProtocolVersion)
	}
	return &out, nil
}

// PrepareCredentials loads DPAPI-protected credentials or performs one-time activation.
func PrepareCredentials(cfg *Config) error {
	if cfg.Agent.LocalOnly {
		return nil
	}
	stored, storedErr := readCredentials()
	if (cfg.Device.DeviceSecret == "" || cfg.Device.MqttToken == "" || cfg.Agent.CredentialRotateURL != "") && storedErr == nil && stored.DeviceSecret != "" && stored.MqttToken != "" {
		cfg.Device.DeviceSecret, cfg.Device.MqttToken = stored.DeviceSecret, stored.MqttToken
	}
	if cfg.Device.DeviceSecret == "" || cfg.Device.MqttToken == "" {
		bootstrap := &Agent{cfg: cfg}
		activated, err := bootstrap.Activate(context.Background())
		if err != nil {
			return fmt.Errorf("device activation failed: %w", err)
		}
		cfg.Device.DeviceSecret, cfg.Device.MqttToken = activated.DeviceSecret, activated.MqttToken
		if err := persistCredentials(DeviceCredentials{DeviceSecret: activated.DeviceSecret, MqttToken: activated.MqttToken}); err != nil {
			return fmt.Errorf("store activated credentials: %w", err)
		}
	}
	if cfg.Device.DeviceSecret == "" || cfg.Device.MqttToken == "" {
		return fmt.Errorf("device credentials are unavailable")
	}
	return nil
}

func (a *Agent) Activate(ctx context.Context) (*ActivateResponse, error) {
	if a.cfg.Agent.ActivationURL == "" || a.cfg.Agent.ActivationCode == "" {
		return nil, fmt.Errorf("activation_url and activation_code are required")
	}
	body := ActivateRequest{SchoolCode: a.cfg.Device.SchoolCode, SN: a.cfg.Device.SN, ActivationCode: a.cfg.Agent.ActivationCode, ProtocolVersion: ProtocolVersion, AgentVersion: AgentVersion}
	var out ActivateResponse
	if err := a.controlRequest(ctx, http.MethodPost, a.cfg.Agent.ActivationURL, body, "", &out); err != nil {
		return nil, err
	}
	if out.DeviceSecret == "" || out.MqttToken == "" {
		return nil, fmt.Errorf("activation response missing credentials")
	}
	return &out, nil
}

func (a *Agent) RotateCredentials(ctx context.Context, endpoint string) (*RotateCredentialsResponse, error) {
	if endpoint == "" {
		endpoint = a.cfg.Agent.CredentialRotateURL
	}
	if endpoint == "" {
		return nil, fmt.Errorf("rotation endpoint is required")
	}
	endpoint = strings.ReplaceAll(endpoint, "{sn}", url.PathEscape(a.cfg.Device.SN))
	var out RotateCredentialsResponse
	if err := a.controlRequest(ctx, http.MethodPost, endpoint, map[string]any{"sn": a.cfg.Device.SN, "protocolVersion": ProtocolVersion, "agentVersion": AgentVersion}, a.credentialsSnapshot().MqttToken, &out); err != nil {
		return nil, err
	}
	if out.DeviceSecret == "" || out.MqttToken == "" {
		return nil, fmt.Errorf("rotation response missing credentials")
	}
	return &out, nil
}

func (a *Agent) controlRequest(ctx context.Context, method, endpoint string, body any, bearer string, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return &controlPlaneHTTPError{Status: resp.StatusCode, Body: strings.TrimSpace(string(data))}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
