// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"encoding/json"
	"os"
	"testing"
)

// 验证服务端 Java 测试生成的向量，直接使用生产 Core 的规范化和验签函数。
func TestSPJavaSignatureContract(t *testing.T) {
	path := os.Getenv("SP_CONTRACT_VECTORS")
	if path == "" {
		t.Skip("set SP_CONTRACT_VECTORS to server/target/go-vectors.json")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		MsgID            string `json:"msgId"`
		Type             string `json:"type"`
		Payload          string `json:"payload"`
		Secret           string `json:"secret"`
		TS               int64  `json:"ts"`
		CanonicalPayload string `json:"canonicalPayload"`
		Sig              string `json:"sig"`
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 6 {
		t.Fatal("expected at least six vectors")
	}
	for _, v := range vectors {
		canonical, err := CanonicalForCommand(v.MsgID, v.Type, v.Payload, v.TS)
		if err != nil {
			t.Fatal(err)
		}
		if !Verify(v.Secret, canonical, v.Sig) {
			t.Fatalf("signature mismatch for %s", v.Payload)
		}
		parsed, err := ParseLoose(v.Payload)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := MarshalCanonical(parsed)
		if err != nil {
			t.Fatal(err)
		}
		if payload != v.CanonicalPayload {
			t.Fatalf("canonical mismatch: Go %s Java %s", payload, v.CanonicalPayload)
		}
	}
}
