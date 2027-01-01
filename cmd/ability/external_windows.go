// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/ability"
	"github.com/ClassAegis/classaegis-service/internal/legacyinstall"
	win "github.com/ClassAegis/classaegis-service/internal/platform/windows"
	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const coreStatusPipe = `\\.\pipe\ClassAegis.Core.Status.v1`
const coreServiceSID = "S-1-5-80-4050093494-510516246-2702723982-3976995981-3254762198"

func serveExternalRegistration(cfg *legacyinstall.Config) {
	// Report only this process's desktop module inventory. Do not bind the
	// executor, start scheduled jobs or start background capability modules.
	host := ability.NewHost(cfg.Agent.IPCToken, func(string, map[string]any) {})
	if err := host.Register(ability.NewDesktopWithMpv(win.New(), cfg.Agent.MpvPath)); err != nil {
		log.Fatal("could not initialize desktop capability inventory")
	}
	for {
		reg := host.Inventory()
		if err := registerExternal(cfg.Agent.IPCToken, reg.Version, reg.Capabilities); err != nil {
			log.Printf("[ability] external Core registration unavailable: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		time.Sleep(30 * time.Second)
	}
}

func registerExternal(token, version string, capabilities []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	access := uint32(windows.READ_CONTROL | windows.SYNCHRONIZE | windows.FILE_READ_ATTRIBUTES | windows.FILE_READ_DATA | windows.FILE_WRITE_DATA)
	conn, err := winio.DialPipeAccessImpLevel(ctx, coreStatusPipe, access, winio.PipeImpLevelIdentification)
	if err != nil {
		return errors.New("Core status pipe unavailable")
	}
	defer conn.Close()
	pipe, ok := conn.(interface{ Fd() uintptr })
	if !ok || !trustedCoreOwner(windows.Handle(pipe.Fd())) {
		return errors.New("Core status pipe owner is not trusted")
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	request := map[string]any{
		"op": "register", "token": token,
		"registration": map[string]any{"version": version, "capabilities": capabilities},
	}
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return errors.New("could not send Ability registration")
	}
	line, err := bufio.NewReaderSize(conn, 1024).ReadSlice('\n')
	var response struct {
		Code int `json:"code"`
	}
	if err != nil || json.Unmarshal(line, &response) != nil || response.Code != 204 {
		return errors.New("Core rejected Ability registration")
	}
	return nil
}

func trustedCoreOwner(pipe windows.Handle) bool {
	sd, err := windows.GetSecurityInfo(pipe, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	if owner.String() == coreServiceSID {
		return true
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && owner.Equals(user.User.Sid)
}
