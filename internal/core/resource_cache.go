// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
)

const resourceLimit = 32 << 20

var resourceTransfer sync.Mutex

func (c *campusAgent) cacheResource(message string, payload map[string]any) (bool, string, string, map[string]any) {
	hash, size := str(payload, "sha256"), num(payload, "size")
	if _, err := hex.DecodeString(hash); err != nil || len(hash) != 64 || hash != strings.ToLower(hash) ||
		!campus.ValidID(message) || size < 1 || size > resourceLimit {
		return false, "E_PARAM", "invalid cache resource metadata", nil
	}
	if c.agent.cfg.Agent.CampusURL == "" || c.agent.cfg.Agent.LocalOnly {
		return false, "E_NOT_CONFIGURED", "campus server required", nil
	}
	if !resourceTransfer.TryLock() {
		return false, "E_CACHE_BUSY", "a download is already running on this device", nil
	}
	defer resourceTransfer.Unlock()
	if err := c.fetchResource(message, hash, size); err != nil {
		return false, "E_DOWNLOAD", err.Error(), nil
	}
	return true, "", "", map[string]any{"sha256": hash, "size": size}
}

func (c *campusAgent) fetchResource(message, hash string, size int64) error {
	dir := filepath.Join(c.root, "resource-cache")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	final, part := filepath.Join(dir, hash), filepath.Join(dir, hash+".part")
	if resourceMatches(final, hash, size) {
		return nil
	}
	if resourceMatches(part, hash, size) {
		_ = os.Remove(final)
		return os.Rename(part, final)
	}
	offset := int64(0)
	if info, err := os.Stat(part); err == nil && info.Size() < size {
		offset = info.Size()
	}
	client := &http.Client{Timeout: 170 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint := c.endpoint("/resource-cache/" + hash + "?" + url.Values{"messageId": {message}}.Encode())
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.agent.credentialsSnapshot().MqttToken)
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		req.Header.Set("If-Range", fmt.Sprintf("%q", hash))
	}
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("campus file download unavailable")
	}
	defer response.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	switch response.StatusCode {
	case http.StatusOK:
		offset = 0
	case http.StatusPartialContent:
		if offset == 0 || response.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size) {
			return fmt.Errorf("invalid download range")
		}
		flags = os.O_WRONLY | os.O_APPEND
	default:
		return fmt.Errorf("campus file download returned HTTP %d", response.StatusCode)
	}
	if response.ContentLength >= 0 && response.ContentLength != size-offset {
		return fmt.Errorf("invalid download length")
	}
	file, err := os.OpenFile(part, flags, 0600)
	if err != nil {
		return err
	}
	n, readErr := io.Copy(file, io.LimitReader(response.Body, size-offset+1))
	closeErr := file.Close()
	if n > size-offset {
		_ = os.Remove(part)
		return fmt.Errorf("download exceeds signed length")
	}
	if readErr != nil || closeErr != nil || n != size-offset {
		return fmt.Errorf("download interrupted")
	}
	if !resourceMatches(part, hash, size) {
		_ = os.Remove(part)
		return fmt.Errorf("download SHA-256 mismatch")
	}
	_ = os.Remove(final)
	return os.Rename(part, final)
}

func resourceMatches(path, hash string, size int64) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(file, size+1))
	return err == nil && n == size && hex.EncodeToString(digest.Sum(nil)) == hash
}
