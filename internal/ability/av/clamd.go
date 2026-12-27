// SPDX-License-Identifier: AGPL-3.0-only
package av

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type client struct {
	network, address string
	localPath        bool
	slots            chan struct{}
	wait, timeout    time.Duration
	maxBytes         int64
	invalid          error
}

func newClient(o Options) *client {
	c := &client{network: "tcp", address: o.Address, slots: make(chan struct{}, o.Threads),
		wait: time.Duration(o.QueueSeconds) * time.Second, timeout: time.Duration(o.TimeoutSeconds) * time.Second, maxBytes: int64(o.MaxFileSizeMB) << 20}
	if o.Socket != "" {
		c.network, c.address = "unix", o.Socket
	} else {
		endpoint, err := netip.ParseAddrPort(c.address)
		if err != nil || endpoint.Port() == 0 || !(endpoint.Addr().IsLoopback() || (o.Deployment == "service" && o.AllowRemote && endpoint.Addr().IsPrivate())) {
			c.invalid = errors.New("clamd 需要本机地址或明确授权的独立服务内网 IP")
		}
	}
	c.localPath = o.Deployment == "embedded" || (o.SharedPaths && !o.AllowRemote)
	return c
}

func (c *client) request(parent context.Context, command string, stream io.Reader) (string, error) {
	if c.invalid != nil {
		return "", c.invalid
	}
	timer := time.NewTimer(c.wait)
	defer timer.Stop()
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-timer.C:
		return "", errors.New("clamd 排队超时")
	case <-parent.Done():
		return "", parent.Err()
	}
	timeout := c.timeout
	if command == "PING" || command == "RELOAD" || command == "VERSION" {
		timeout = min(timeout, 5*time.Second)
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, c.network, c.address)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return "", err
	}
	if _, err = io.WriteString(conn, "z"+command+"\x00"); err != nil {
		return "", err
	}
	if stream != nil {
		if err = writeStream(conn, stream, c.maxBytes); err != nil {
			return "", err
		}
	}
	reply, err := bufio.NewReaderSize(conn, 65536).ReadSlice(0)
	if err != nil {
		return "", fmt.Errorf("clamd 响应不完整: %w", err)
	}
	return string(reply[:len(reply)-1]), nil
}

func writeStream(w io.Writer, r io.Reader, limit int64) error {
	buf := make([]byte, 64*1024+4)
	for {
		n, err := r.Read(buf[4:])
		limit -= int64(n)
		if limit < 0 {
			return errors.New("超出 StreamMaxLength")
		}
		if n > 0 {
			binary.BigEndian.PutUint32(buf, uint32(n))
			if _, writeErr := w.Write(buf[:n+4]); writeErr != nil {
				return writeErr
			}
		}
		if err == io.EOF {
			_, err = w.Write([]byte{0, 0, 0, 0})
			return err
		}
		if err != nil {
			return err
		}
	}
}

func (c *client) ping(ctx context.Context) error {
	reply, err := c.request(ctx, "PING", nil)
	if err == nil && reply != "PONG" {
		return fmt.Errorf("clamd PING: %q", reply)
	}
	return err
}

func (c *client) scan(ctx context.Context, path string, info os.FileInfo) (string, error) {
	if info.Size() > c.maxBytes {
		return "", errors.New("文件超过扫描上限")
	}
	command, target := "INSTREAM", "stream"
	var stream io.Reader
	if c.localPath && info.Size() > 0 && !strings.ContainsAny(path, "\r\n") {
		target = filepath.Clean(path)
		command = "SCAN " + target
	} else {
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		stream = f
	}
	reply, err := c.request(ctx, command, stream)
	if err != nil {
		return "", err
	}
	result, ok := strings.CutPrefix(reply, target+": ")
	if !ok {
		return "", fmt.Errorf("clamd 响应异常: %q", reply)
	}
	if result == "OK" {
		return "", nil
	}
	if name, found := strings.CutSuffix(result, " FOUND"); found && strings.TrimSpace(name) != "" {
		if strings.HasPrefix(name, "Heuristics.Limits.Exceeded") {
			return "", errors.New(name)
		}
		return name, nil
	}
	return "", fmt.Errorf("clamd: %q", result)
}
