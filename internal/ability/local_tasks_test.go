// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"testing"

	"github.com/ClassAegis/classaegis-service/internal/ipc"
)

func TestAbilityExecutionJournalPreventsReplayAndDistinguishesRestart(t *testing.T) {
	dir := t.TempDir()
	first := &localExecutions{dir: dir}
	id := "ui-00000000000000000000000000000100"
	if err := first.accept(id); err != nil {
		t.Fatal(err)
	}
	if got, err := first.lookup(id); err != nil || got.State != "running" {
		t.Fatalf("%+v %v", got, err)
	}
	second := &localExecutions{dir: dir}
	if got, err := second.lookup(id); err != nil || got.State != "interrupted" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := second.accept(id); err == nil {
		t.Fatal("accepted task could be executed twice")
	}
	first.finish(id, ipc.ExecuteResponse{OK: true, Result: map[string]any{"deletedFiles": 2}})
	if got, err := second.lookup(id); err != nil || got.State != "finished" || !got.Response.OK || got.Response.Result["deletedFiles"] != float64(2) {
		t.Fatalf("durable outcome: %+v %v", got, err)
	}
}
