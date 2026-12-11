package claude

import (
	"context"
	"fmt"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func (d *protocolDriver) OnStart(ctx context.Context, io agentbridge.ProtocolIO) error {
	if d.written {
		return nil
	}
	prompt := d.req.Prompt
	if d.req.ResumeSessionID != "" {
		prompt = resumeExternalWorkInstruction + "\n\n" + prompt
	}
	body, err := marshalClaudeUserFrame(prompt)
	if err != nil {
		return fmt.Errorf("claude driver: marshal user frame: %w", err)
	}
	if err := io.WriteStdin(ctx, body); err != nil {
		return fmt.Errorf("claude driver: write user frame: %w", err)
	}
	d.written = true
	return nil
}

const resumeExternalWorkInstruction = `[Riido continuation]
Continue this existing conversation. A previous local timeout or interrupted wait does not prove that an external build, deployment, migration, or other side effect failed.
Before repeating any previously started action, inspect its existing operation ID, saved receipt, and authoritative live status. If it is running, monitor that same operation. If it succeeded, verify its result and continue only the remaining steps. If it failed, inspect that failure before deciding whether a retry is safe. If its outcome or identity cannot be established, explain what must be checked and request the required user action; do not blindly rerun, roll back, or claim success. This does not grant new permissions or approve additional deployment scope.`
