package securecredential

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestSameDeviceRecoveryProofBindsEnvironmentAndExactCommitment(t *testing.T) {
	key, _, _ := installationGolden(t)
	p := SameDeviceRecoveryProof{Resource: "https://monolith.api.riido.io", ClientID: "riido-cli", InstallationID: "fixture-installation", KeyFingerprint: key.KeyFingerprint, DeviceID: "dev_" + strings.Repeat("3", 32), OwnerID: "fixture-owner", RequestID: strings.Repeat("A", 43), NextHash: strings.Repeat("5", 64), RecoveryHash: strings.Repeat("6", 64)}
	message, err := p.message(key)
	if err != nil {
		t.Fatal(err)
	}
	const digest = "5477be7153066baf385906b5d112bf48e70fcb51950096a748bf7c6f998ce451"
	if fmt.Sprintf("%x", sha256.Sum256(message)) != digest {
		t.Fatal("protocol frame mismatch")
	}
	prod := p
	prod.Resource = "https://monolith.riido.io"
	prodMessage, err := prod.message(key)
	if err != nil || string(prodMessage) == string(message) {
		t.Fatal("missing production-specific proof")
	}
	if fmt.Sprintf("%x", sha256.Sum256(prodMessage)) != "6852b41087e171dc9274335227195c2fec81c63c3301a7b49101d0f12ba22d4b" {
		t.Fatal("production proof frame mismatch")
	}
	other := p
	other.OwnerID = "other-owner"
	otherMessage, err := other.message(key)
	if err != nil || string(otherMessage) == string(message) {
		t.Fatal("owner was not bound")
	}
	for _, change := range []func(*SameDeviceRecoveryProof){
		func(p *SameDeviceRecoveryProof) { p.Resource = "https://monolith.riido.io/" },
		func(p *SameDeviceRecoveryProof) { p.Resource = "https://example.test" },
		func(p *SameDeviceRecoveryProof) { p.KeyFingerprint = strings.Repeat("a", 64) },
		func(p *SameDeviceRecoveryProof) { p.DeviceID = "other-device" },
		func(p *SameDeviceRecoveryProof) { p.NextHash = "invalid" },
	} {
		modified := p
		change(&modified)
		if _, err := modified.message(key); err == nil {
			t.Fatal("invalid binding admitted")
		}
	}
}
