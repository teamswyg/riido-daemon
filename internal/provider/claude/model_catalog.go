package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/process/childenv"
	"github.com/teamswyg/riido-daemon/internal/process/execwindow"
)

type CatalogModel struct {
	ModelID string
	Label   string
}

const catalogRequestID = "riido-model-catalog"

// ModelCatalog reads the CLI's SDK initialization data without submitting a turn.
// The selected executable owns model availability and alias display versions.
func ModelCatalog(ctx context.Context, executable string) ([]CatalogModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "riido-claude-models-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd := exec.CommandContext(ctx, executable,
		"--print", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`,
		"--settings", `{"disableAllHooks":true}`, "--setting-sources", "user",
		"--tools", "", "--disable-slash-commands", "--no-session-persistence")
	cmd.Dir = dir
	cmd.Env = append(childenv.Environ(), "DISABLE_AUTOUPDATER=1")
	cmd.WaitDelay = 100 * time.Millisecond
	execwindow.Hide(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		cancel()
		_ = stdin.Close()
		_ = cmd.Wait()
	}()
	if _, err := io.WriteString(stdin, `{"type":"control_request","request_id":"`+catalogRequestID+`","request":{"subtype":"initialize"}}`+"\n"); err != nil {
		return nil, err
	}
	scanner := bufio.NewScanner(io.LimitReader(stdout, 1<<20))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		var frame struct {
			Type     string `json:"type"`
			Response struct {
				Subtype   string          `json:"subtype"`
				RequestID string          `json:"request_id"`
				Response  json.RawMessage `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal(scanner.Bytes(), &frame) != nil || frame.Type != "control_response" || frame.Response.RequestID != catalogRequestID {
			continue
		}
		if frame.Response.Subtype != "success" {
			break
		}
		return parseModelCatalog(frame.Response.Response)
	}
	return nil, errors.New("claude native model catalog unavailable")
}

func parseModelCatalog(body []byte) ([]CatalogModel, error) {
	var data struct {
		Models []struct {
			Value         string `json:"value"`
			ResolvedModel string `json:"resolvedModel"`
			DisplayName   string `json:"displayName"`
			Overflow      bool   `json:"overflow"`
		} `json:"models"`
	}
	if json.Unmarshal(body, &data) != nil {
		return nil, errors.New("claude native model catalog invalid")
	}
	var models []CatalogModel
	seen := map[string]bool{}
	for _, row := range data.Models {
		id, label := strings.TrimSpace(row.Value), strings.TrimSpace(row.DisplayName)
		if row.Overflow || id == "default" || id == "" || len(id) > 256 || strings.ContainsAny(id, "\r\n\x00") || seen[id] {
			continue
		}
		if label == "" || len(label) > 256 || strings.ContainsAny(label, "\r\n\x00") {
			label = id
		}
		label, err := versionedCatalogLabel(id, row.ResolvedModel, label)
		if err != nil {
			return nil, err
		}
		models = append(models, CatalogModel{ModelID: id, Label: label})
		seen[id] = true
	}
	if len(models) == 0 {
		return nil, errors.New("claude native model catalog empty")
	}
	return models, nil
}
