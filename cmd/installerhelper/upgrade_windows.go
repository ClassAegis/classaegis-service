// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const backupDir = ".classaegis-rollback"

type component struct {
	Path   string
	Size   int64
	SHA256 string
}

func manifest(path string) ([]component, error) {
	return readManifest(path, components)
}

func readManifest(path string, required []string) ([]component, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var items []component
	if err = json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &items); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i := range items {
		item := &items[i]
		name := filepath.FromSlash(item.Path)
		key := strings.ToLower(name)
		if key == "conf\\config.toml" || strings.HasPrefix(key, ".classaegis") || !filepath.IsLocal(name) || filepath.Clean(name) != name || seen[key] || len(item.SHA256) != 64 || item.Size < 0 {
			return nil, fmt.Errorf("invalid component %q", name)
		}
		item.Path = name
		seen[key] = true
	}
	for _, name := range required {
		if name != "ClassAegisService.exe" && !seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("missing component %s", name)
		}
	}
	return items, nil
}

func verify(root, source string) error {
	items, err := manifest(source)
	if err != nil {
		return err
	}
	for _, item := range items {
		f, err := os.Open(filepath.Join(root, item.Path))
		if err != nil {
			return err
		}
		hash := sha256.New()
		n, err := io.Copy(hash, f)
		f.Close()
		if err != nil {
			return err
		}
		if n != item.Size || fmt.Sprintf("%x", hash.Sum(nil)) != item.SHA256 {
			return fmt.Errorf("component verification failed: %s", item.Path)
		}
	}
	original, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	installed, err := os.ReadFile(filepath.Join(root, "components.json"))
	if err != nil || !bytes.Equal(original, installed) {
		return errors.New("installed manifest mismatch")
	}
	ui, err := pe.Open(filepath.Join(root, "ClassAegisService.exe"))
	if err != nil {
		return err
	}
	defer ui.Close()
	if ui.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return errors.New("unexpected UI architecture")
	}
	return initialize(root)
}

// Only the incoming package defines the replacement set. Existing user
// configuration, device credentials, logs and quarantine stay in place.
func replacementSet(source string) ([]string, error) {
	items, err := manifest(source)
	if err != nil {
		return nil, err
	}
	names := []string{"ClassAegisService.exe", "components.json", "uninstall.exe"}
	for _, item := range items {
		names = append(names, item.Path)
	}
	return names, nil
}

func checkPath(root, name string) error {
	path := root
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return fmt.Errorf("unsafe upgrade path %s", path)
		}
	}
	return nil
}

func backup(root, source string) error {
	names, err := replacementSet(source)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, backupDir)
	if err = checkPath(root, backupDir); err != nil {
		return err
	}
	if _, err = os.Stat(dir); err == nil {
		if err = matchingBackup(dir, source); err != nil {
			return err
		}
		if err = rollback(root, source); err != nil {
			return err
		}
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "package.sha"), []byte(fmt.Sprintf("%x", sha256.Sum256(data))), 0600); err != nil {
		return err
	}
	for _, name := range names {
		if err = checkPath(root, name); err != nil {
			return err
		}
		src, dst := filepath.Join(root, name), filepath.Join(dir, name)
		info, err := os.Stat(src)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected component file: %s", src)
		}
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		if err = os.Rename(src, dst); err != nil {
			return err
		}
	}
	// Before this marker, missing backups may still be originals.
	return os.WriteFile(filepath.Join(dir, "ready"), nil, 0600)
}

func rollback(root, source string) error {
	names, err := replacementSet(source)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, backupDir)
	if err = checkPath(root, backupDir); err != nil {
		return err
	}
	if err = matchingBackup(dir, source); err != nil {
		return err
	}
	marker := filepath.Join(dir, "ready")
	if _, err = os.Stat(marker); err == nil {
		// Remove partial replacements first. A retry must never remove a restored file.
		for _, name := range names {
			if err = checkPath(root, name); err != nil {
				return err
			}
			if err = os.Remove(filepath.Join(root, name)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if err = os.Remove(marker); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	for _, name := range names {
		if err = checkPath(dir, name); err != nil {
			return err
		}
		src := filepath.Join(dir, name)
		if _, err = os.Stat(src); os.IsNotExist(err) {
			continue
		}
		if err = checkPath(root, name); err != nil {
			return err
		}
		if err = os.Rename(src, filepath.Join(root, name)); err != nil {
			return err
		}
	}
	return clearBackup(root, source, backupDir)
}

func matchingBackup(dir, source string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	digest, err := os.ReadFile(filepath.Join(dir, "package.sha"))
	if err != nil {
		return err
	}
	if string(digest) != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return errors.New("recover interrupted installation with its original installer first")
	}
	return nil
}

func commit(root, source string) error {
	const old = backupDir + "-committed"
	if err := os.Rename(filepath.Join(root, backupDir), filepath.Join(root, old)); err != nil {
		return err
	}
	if err := clearBackup(root, source, old); err != nil {
		log.Printf("backup cleanup: %v", err)
	}
	return nil
}

func clearBackup(root, source, folder string) error {
	names, err := replacementSet(source)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, folder)
	if err = checkPath(root, folder); err != nil {
		return err
	}
	if err = os.Remove(filepath.Join(dir, "ready")); err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, name := range names {
		if err = checkPath(dir, name); err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		if err = os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		for parent := filepath.Dir(path); parent != dir; parent = filepath.Dir(parent) {
			if os.Remove(parent) != nil {
				break
			}
		}
	}
	if err = os.Remove(filepath.Join(dir, "package.sha")); err != nil && !os.IsNotExist(err) {
		return err
	}
	err = os.Remove(dir)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
