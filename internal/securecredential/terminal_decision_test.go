package securecredential

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// Shared with the API and Swift helper. Uses the public P-256 generator.
func TestTerminalDecisionVector(t *testing.T) {
	key := InstallationPublicKey{Algorithm: InstallationKeyAlgorithm, PublicKey: "BGsX0fLhLEJH-Lzm5WOkQPJ3A32BLeszoPShOUXYmMKWT-NC4v4af5uO5-tKfA-eFivOM1drMV7Oy7ZAaDe_UfU", KeyFingerprint: "698bea63dc44a344663ff1429aea10842df27b6b991ef25866b2c6c02cdcc5be"}
	p := TerminalDecisionProof{Resource: "https://monolith.api.riido.io", ClientID: "riido-cli", KeyFingerprint: key.KeyFingerprint, Action: "trash-delete", TargetHash: "42f5025f75a044db6058a16aafb1e7d462dbae73259abb936d5a3c294a8c2f10", Challenge: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8"}
	msg, err := p.message(key)
	sum := sha256.Sum256(msg)
	if err != nil || hex.EncodeToString(sum[:]) != "348dd66db56895b6995cecca07229f07bd48b774c9d49f2e6457faddf7cd2a74" {
		t.Fatal("terminal proof wire format changed")
	}
	p.Action = "workspace-delete"
	if _, err = p.message(key); err == nil {
		t.Fatal("browser-only action")
	}
}
