package helpers

import (
	"crypto/ed25519"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

// The paired computers live in the tables since phase 3.8 a2 (store/helpers_test.go tests them); what is tested
// here is the pairing's pure parts.

// t0 is the tests' clock start (runs_test.go).
var t0 = time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)

func moveProof(secret, code string) string {
	return hex.EncodeToString(ed25519.Sign(MoveKey(secret), []byte("hops-helper-move-v2 "+code)))
}

// A pairing code: 16 characters of Crockford's base32 in groups of four; stored upper case without dashes or
// spaces, so a code typed in lower case or with its dashes moved still works.
func TestPairingCodeShape(t *testing.T) {
	code, err := NewPairingCode()
	if err != nil || len(code) != 19 || strings.Count(code, "-") != 3 || strings.ContainsAny(code, "ILOU") {
		t.Fatalf("code %q %v", code, err)
	}
	if CanonCode(strings.ToLower(" "+code[:7]+"-"+code[7:])) != strings.ReplaceAll(code, "-", "") {
		t.Errorf("CanonCode of %q", code)
	}
	if id, secret, ok := ParseAuth("HOPS-Helper abc.def"); !ok || id != "abc" || secret != "def" {
		t.Errorf("ParseAuth: %q %q %v", id, secret, ok)
	}
	for _, bad := range []string{"", "Bearer abc.def", "HOPS-Helper abc", "HOPS-Helper .def", "HOPS-Helper abc."} {
		if _, _, ok := ParseAuth(bad); ok {
			t.Errorf("ParseAuth(%q) ok", bad)
		}
	}
}

// The same vector as the helper's link.TestMoveProofVector: the Move key
// of "test-secret-0001" (Ed25519 from the seed HMAC-SHA256(secret,
// "hops-helper-move-key-v2")), and its signature of
// "hops-helper-move-v2 K7Q1-ABCD".
const (
	moveVectorPublic = "5e0accf5176c4243e2abeafd3ace4a0b7423473e11b005c8c048566e0cb9130e"
	moveVectorProof  = "fa7aa6b7937c2fc474627bcd9d5fe6f6f28101fada39f7e4cbc72a0669d7b05972b96aa78375bef473d53b759b93602feb294955b7e204792b6031524233f902"
)

func TestMoveKeyVector(t *testing.T) {
	pub := MoveKey("test-secret-0001").Public().(ed25519.PublicKey)
	if got := hex.EncodeToString(pub); got != moveVectorPublic {
		t.Errorf("MoveKey public = %s, want %s", got, moveVectorPublic)
	}
	if got := moveProof("test-secret-0001", "K7Q1-ABCD"); got != moveVectorProof {
		t.Errorf("proof = %s", got)
	}
	if !VerifyMoveProof(pub, "K7Q1-ABCD", moveVectorProof) || !VerifyMoveProof(pub, "K7Q1-ABCD", strings.ToUpper(moveVectorProof)) {
		t.Error("the pinned proof doesn't verify")
	}
	for name, c := range map[string][2]string{
		"other code": {"K7Q1-ABCE", moveVectorProof},
		"short":      {"K7Q1-ABCD", moveVectorProof[:126]},
		"not hex":    {"K7Q1-ABCD", "zz" + moveVectorProof[2:]},
		"empty":      {"K7Q1-ABCD", ""},
	} {
		if VerifyMoveProof(pub, c[0], c[1]) {
			t.Errorf("%s verified", name)
		}
	}
	if VerifyMoveProof(nil, "K7Q1-ABCD", moveVectorProof) {
		t.Error("verified with no key")
	}
}
