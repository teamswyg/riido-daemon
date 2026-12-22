package main

import (
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/logging"
)

func cliLinkIPCFixture(t *testing.T, settings daemonSettings, raw string) []byte {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	go handleDaemonConn(server, startFlags{}, settings, time.Now(), nil, nil, nil, nil, logging.NewWriterLogger(io.Discard))
	if _, err := io.WriteString(client, raw+"\n"); err != nil {
		t.Fatal(err)
	}
	response, err := io.ReadAll(client)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestCLILinkIPCDoesNotSubstituteDaemonID(t *testing.T) {
	settings := daemonSettings{CLIAPIResource: "https://resource.test", SaaSURL: "https://cp.test", DaemonID: "display-daemon", DeviceSecret: "synthetic-secret"}
	response := cliLinkIPCFixture(t, settings, `{"method":"cli_installation_link_info","schema_version":"riido-cli-device-link-ipc.v1"}`)
	var reply contextcli.CLIInstallationLinkReply
	if json.Unmarshal(response, &reply) != nil || reply.OK || reply.Error == nil || reply.Error.Code != "LINK_UNSUPPORTED" || strings.Contains(string(response), settings.DaemonID) {
		t.Fatal("linking substituted the display daemon ID")
	}
}

func TestCLILinkIPCRejectsTrailingRequestPreservingLegacyDecode(t *testing.T) {
	settings := loadDaemonSettingsForTest(t, saasDeviceCredentialEnv())
	response := cliLinkIPCFixture(t, settings, `{"method":"cli_installation_link_info","schema_version":"riido-cli-device-link-ipc.v1"}{}`)
	var reply contextcli.CLIInstallationLinkReply
	if json.Unmarshal(response, &reply) != nil || reply.Error == nil || reply.Error.Code != "LINK_INVALID_REQUEST" {
		t.Fatal("trailing new-method request accepted")
	}
	legacy := cliLinkIPCFixture(t, settings, `{"method":"health","future_extension":"preserved"}`)
	if !strings.Contains(string(legacy), `"health":"ok"`) {
		t.Fatal("new strict decoding changed legacy health compatibility")
	}
}

func TestCLILinkIPCInfoUsesExplicitResourceAndCurrentDevice(t *testing.T) {
	env := saasDeviceCredentialEnv()
	env["RIIDO_CLI_API_URL"] = "https://monolith.example.test"
	settings := loadDaemonSettingsForTest(t, env)
	body := cliLinkIPCFixture(t, settings, `{"method":"cli_installation_link_info","schema_version":"riido-cli-device-link-ipc.v1"}`)
	var reply struct {
		SchemaVersion string `json:"schema_version"`
		OK            bool   `json:"ok"`
		Data          struct {
			Resource string `json:"resource"`
			DeviceID string `json:"device_id"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &reply) != nil || reply.SchemaVersion != "riido-cli-device-link-ipc.v1" || !reply.OK || reply.Data.Resource != env["RIIDO_CLI_API_URL"] || reply.Data.DeviceID != settings.DeviceID {
		t.Fatal("explicit device link information is unavailable or incorrectly bound")
	}
	if strings.Contains(string(body), settings.DeviceSecret) || strings.Contains(string(body), settings.SaaSURL) {
		t.Fatal("info exposed daemon credential or transport settings")
	}
}

func TestCLILinkIPCDoesNotUseDisplayURLOrDefaultResource(t *testing.T) {
	env := saasDeviceCredentialEnv()
	env[envServerURL] = "https://display-only.example.test"
	settings := loadDaemonSettingsForTest(t, env)
	body := cliLinkIPCFixture(t, settings, `{"method":"cli_installation_link_info","schema_version":"riido-cli-device-link-ipc.v1"}`)
	var reply struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &reply) != nil || reply.OK || reply.Error.Code != "LINK_UNSUPPORTED" {
		t.Fatal("missing explicit resource did not close only the new linking surface")
	}
}

func TestNewLinkReadinessUsesEnrolledGeneration(t *testing.T) {
	const legacyID = "dev_0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		name, id, generation string
		ready                bool
	}{
		{"legacy", legacyID, "", false},
		{"converted", legacyID, "covb_" + strings.Repeat("a", 64), true},
		{"covered", "dcov_0123456789abcdef0123456789abcdef", "native-generation", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := daemonSettings{SaaSURL: "https://cp.test", CLIAPIResource: "https://resource.test", DeviceID: tc.id, DeviceSecret: "synthetic-secret", ExecutionCoverageGeneration: tc.generation}
			reply := cliLinkIPCFixture(t, settings, `{"method":"cli_installation_link_ready","schema_version":"riido-cli-device-link-ipc.v1"}`)
			data, err := contextcli.DecodeCLIInstallationLinkReply(reply, contextcli.IPCMethodCLIInstallationLinkReady)
			if tc.ready {
				if err != nil || data.DeviceID != tc.id || data.Resource != settings.CLIAPIResource {
					t.Fatalf("registered device rejected: %v", err)
				}
			} else if err == nil || err.Error() != "LINK_DEVICE_NOT_READY" {
				t.Fatalf("legacy readiness error = %v", err)
			}
		})
	}
}
