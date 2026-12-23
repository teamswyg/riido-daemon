package main

import (
	"slices"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/clicompletion"
)

var completionShells = []string{"bash", "zsh", "fish", "powershell"}

// This catalog describes supported human-terminal grammar, not runtime access.
// Keep opaque values nil: completion must never enumerate files or remote data.
func completionCatalog() []clicompletion.Command {
	var result []clicompletion.Command
	user := func(path, values string, bools ...string) {
		cmd := clicompletion.Command{Path: path, Flags: append([]string{"--help", "-h", "--json", "--no-input", "--no-color"}, bools...), Values: map[string][]string{"--profile": {"local", "staging", "production"}, "--auth-origin": {"browser", "desktop"}, "--format": {"text", "json"}, "--timeout": nil}}
		for name := range strings.FieldsSeq(values) {
			cmd.Values[name] = nil
		}
		result = append(result, cmd)
	}
	user("config link", "--workspace --team-id --project-id")
	user("config target", "", "--verify")
	user("config unlink", "")
	for _, sub := range []string{"list", "get", "set"} {
		user(string(mainCommandConfig)+" "+sub, "")
		if sub != "list" {
			result[len(result)-1].Positionals = func(previous []string) []string {
				if len(previous) == 0 {
					return configKeys
				}
				if sub == "set" && len(previous) == 1 {
					switch previous[0] {
					case "profile":
						return []string{"local", "staging", "production"}
					case "auth_origin":
						return []string{"browser", "desktop"}
					case "format":
						return []string{"json", "text"}
					}
				}
				return nil
			}
		}
	}
	user(string(mainCommandJob)+" status", "")
	user(string(mainCommandJob)+" wait", "")
	user(string(mainCommandJob)+" cancel", "", "--dry-run")
	user(string(mainCommandComment)+" add", "--input-format --request-id --locator-version --work --team-id --workspace --body --idempotency-key", "--dry-run")
	user("comment reply", "--input-format --request-id --locator-version --work --team-id --workspace --body --idempotency-key --parent-id", "--dry-run")
	user("comment react", "--work --team-id --workspace --idempotency-key --comment-id --emoji", "--dry-run")
	user("comment update", "--work --team-id --workspace --body --idempotency-key --comment-id", "--dry-run")
	user("comment delete", "--work --team-id --workspace --idempotency-key --comment-id", "--dry-run")
	for _, action := range []string{"link", "heartbeat", "release", "push"} {
		values := "--work --team-id --workspace --thread-id --idempotency-key"
		if action != "link" {
			values += " --lease-id"
		}
		if action == "push" {
			user(string(mainCommandSession)+" "+action, values+" --summary", "--dry-run", "--wait")
		} else {
			user(string(mainCommandSession)+" "+action, values, "--dry-run")
		}
	}
	for _, action := range []string{"step start", "step done", "brief get", "brief put"} {
		flags := "--work --workspace --team-id --thread-id"
		if action == "brief get" {
			user("run "+action, flags)
			continue
		}
		if action == "brief put" {
			flags += " --if-version --entries"
		}
		user("run "+action, flags+" --lease-id --idempotency-key", "--dry-run")
	}
	user(string(mainCommandWorkspace)+" dashboard", "--workspace --team-id --from --through --page --limit")
	user(string(mainCommandWorkspace)+" billing", "--workspace --open")
	user(string(mainCommandWorkspace)+" integration", "--workspace", "--open")
	user(string(mainCommandWorkspace)+" admin-change", "--workspace --name --team-id --team-key --email --role --member-id")
	user(string(mainCommandWorkspace)+" admin-status", "--request-id")
	user(string(mainCommandWorkspace)+" admin-access", "--workspace --team-id")
	user(string(mainCommandWorkspace)+" list", "--view --limit --cursor")
	user(string(mainCommandWorkspace)+" use", "")
	user("work options project-teams", "--workspace --page --limit")
	user("work options teams", "--workspace --page --limit --view", "--include-members")
	for _, kind := range []string{"projects", "milestones"} {
		user("work options "+kind, "--view --workspace --page --limit", "--with-updated-at")
	}
	for _, kind := range []string{"members", "statuses", "priorities", "labels", "estimates", "task-templates"} {
		user("work options "+kind, "--view --workspace --team --team-id --is-removed --page --limit")
	}
	user("work move", "--workspace --team-id --project-id --milestone-id --idempotency-key", "--clear-project", "--clear-milestone", "--confirm", "--dry-run")
	user("work priorities", "--workspace --team-id")
	user("work trash", "--workspace --team-id --idempotency-key", "--dry-run", "--confirm")
	user("work convert", "--workspace --team-id --to --section-id --idempotency-key", "--dry-run")
	user("work browse", "--urgent --importance --workspace --team-id --type --section-id --query --member-ids --label-ids --status-ids --project-ids --order-by --order --page --limit --known-digest --view --urgent --importance", "--archived", "--include-archived")
	user("work changes", "--workspace --team-id --type --start-date --end-date --order --page --limit")
	user("work options workspace-members", "--workspace")
	user("backlog get", "--get-document --workspace --team-id --known-digest --view", "--digest")
	user("work batch", "--workspace --team-id --targets --idempotency-key --confirm --add-member --remove-member --add-label --remove-label --member-ids --label-ids --priority-id --priority-score", "--dry-run")
	result[len(result)-1].Positionals = func(previous []string) []string {
		if len(previous) == 0 {
			return []string{"start", "done", "archive", "restore", "update"}
		}
		return nil
	}
	for _, action := range []string{"add", "remove"} {
		user("work relations "+action, "--type --workspace --team-id --target-team-id --idempotency-key", "--dry-run")
	}
	user("work receipt", "--workspace --team-id --idempotency-key")
	user("work templates", "--workspace --team-id")
	user("work template get", "--workspace --team-id")
	user("work create", "--return-component-data --board-order --input-format --project-id --milestone-id --template-id --workspace --team-id --title --description --description-file --parent --start-date --end-date --timezone --member-ids --label-ids --priority-id --priority-score --status-id --idempotency-key", "--dry-run", "--prompt", "--is-template", "--at-once")
	user("work update", "--attributes --project-id --milestone-id --metadata-description --return-component-data --cancellation-reason --component-order --board-order --input-format --return-content --urgent --importance --expected-revision --add-member --remove-member --add-label --remove-label --estimate --workspace --team-id --title --description --description-file --parent --start-date --end-date --timezone --member-ids --label-ids --priority-id --priority-score --status-id --idempotency-key", "--clear-project", "--clear-milestone", "--clear-parent", "--clear-estimate", "--clear-start-date", "--clear-end-date", "--dry-run", "--prompt", "--clear-metadata-description")
	user("work delete", "--workspace --version", "--status", "--dry-run")
	user("work delete-preview", "--workspace --page --limit --version")
	for _, sub := range []workCommand{workCommandArchive, workCommandRestore} {
		user("work "+string(sub), "--workspace --team-id --idempotency-key", "--dry-run")
	}
	for _, sub := range []workCommand{workCommandStart, workCommandDone} {
		user("work "+string(sub), "--workspace --team-id --status-id --idempotency-key", "--dry-run")
	}
	for _, sub := range []workCommand{workCommandList, workCommandMine} {
		user("work "+string(sub), "--team --team-id --workspace --cursor --limit --member-id --status-id --label-id --project-id --sprint-id --query --start-from --start-through --due-from --due-through --timezone --sort", "--archived")
	}
	user("work get", "--include-body --team-id --team --workspace --fields --known-digest --view", "--digest")
	for _, sub := range []workCommand{workCommandBranch, workCommandTree, workCommandRelations} {
		user(string(mainCommandWork)+" "+string(sub), "--team-id --team --workspace")
	}
	user(string(mainCommandWork)+" "+string(workCommandComments), "--view --team-id --team --workspace --page --limit --kind --version")
	user(string(mainCommandWork)+" "+string(workCommandReplies), "--view --team-id --team --workspace --comment-id --page --limit --kind --version")
	user(string(mainCommandWork)+" "+string(workCommandActivity), "--team-id --team --workspace --page --limit")
	user(string(mainCommandWork)+" "+string(workCommandSearch), "--workspace --query --limit --cursor --team-ids --project-ids --component-types --is-done --search-mode", "--include-snippet")
	body := "--team-id --team --part --version --offset --limit --comment-id --page --comments-limit"
	user(string(mainCommandWork)+" "+string(workCommandBody), body+" --kind --workspace")
	user("intake list", "--view --created-at-start --created-at-end --order --team-id --page --limit --urgent --status --label-ids --created-by-ids", "--closed")
	for _, cmd := range sprintWrites {
		user("sprint "+cmd.name, "--workspace --team-id --idempotency-key "+strings.Join(cmd.fields, " "), "--dry-run")
	}
	user("sprint current", "--team-id")
	user("sprint list", "--team-id --page --limit")
	user("sprint get", "--team-id")
	user("backlog sections", "--flat --page --limit --query --urgent --importance --label-ids --member-ids --conversed --team-id")
	user("backlog list", "--team-id --section-id --page --limit")
	for _, cmd := range backlogWrites {
		flags := []string{"--dry-run"}
		if cmd.name == "section-delete" {
			flags = append(flags, "--include-items")
		}
		user("backlog "+cmd.name, "--team-id --workspace --idempotency-key "+strings.Join(cmd.fields, " "), flags...)
	}
	user("intake get", "--team-id", "--body")
	for _, cmd := range intakeWrites {
		user("intake "+cmd.name, "--team-id --workspace --idempotency-key "+strings.Join(cmd.flags, " "), "--dry-run")
	}
	user("inbox list", "--workspace --page --limit", "--unread")
	user("inbox mentions", "--workspace --page --limit", "--unread")
	user("inbox subscription", "--workspace --team-id --kind")
	user("inbox subscribe", "--workspace --team-id --kind")
	user("inbox unsubscribe", "--workspace --team-id --kind")
	user("inbox read", "--workspace")
	user(string(mainCommandDocument)+" edit", "--input-format --return-content --team-id --kind --workspace --description --file --expected-revision --idempotency-key", "--clear", "--dry-run", "--confirm")
	user(string(mainCommandDocument)+" restore", "--team-id --kind --workspace --version-id --expected-revision --idempotency-key", "--dry-run", "--confirm")
	user(string(mainCommandDocument)+" get", "--representation --team-id --kind")
	user(string(mainCommandDocument)+" history", "--team-id --workspace --page --limit")
	user(string(mainCommandDocument)+" version", "--team-id --workspace --version-id")
	user("meeting cards", "--workspace --team-id --page --limit")
	user("meeting links", "--workspace --team-id --page --limit --link-id")
	user("meeting templates", "--view --workspace --team-id --query --page --limit")
	const meetingWriteFlags = "--workspace --team-id --idempotency-key"
	const scheduleFlags = meetingWriteFlags + " --start --expected-updated-at"
	user("meeting from-template", scheduleFlags, "--dry-run", "--confirm")
	user("meeting repeat", scheduleFlags+" --frequency --timezone --days", "--dry-run", "--confirm")
	for _, entry := range meetingEditCommands {
		flags := []string{"--dry-run", "--confirm"}
		if entry.name == "edit" {
			flags = append(flags, "--clear-description", "--clear-location", "--clear-color")
		}
		user("meeting "+entry.name, meetingWriteFlags+" "+entry.flags, flags...)
	}
	user("meeting link-add", meetingWriteFlags+" --url --name --description", "--dry-run", "--confirm")
	user("meeting link-edit", meetingWriteFlags+" --link-id --url --name --description", "--dry-run", "--confirm")
	user("meeting link-delete", meetingWriteFlags+" --link-id", "--dry-run", "--confirm")
	user("meeting card-delete", meetingWriteFlags+" --card-id", "--dry-run", "--confirm")
	user("meeting card-convert", meetingWriteFlags+" --component-type --parent-id --body --destination-team-id --stage --status-id --member-ids --end-date --backlog-section-id --team-ids --lead-member-id --card-id --title", "--dry-run", "--confirm")
	user(string(mainCommandMeeting)+" body", body+" --board-cursor --board-limit")
	user(string(mainCommandMeeting)+" get", "--include-body --view --workspace --team-id --team --cursor --limit")
	user(string(mainCommandMeeting)+" list", "--view --work --team-id --team --workspace --locator-version --query --from --until --page --limit", "--calendar")
	user(string(mainCommandMeeting)+" delete", "--team-id --workspace --expected-updated-at --idempotency-key", "--dry-run", "--confirm")
	user(string(mainCommandMeeting)+" comments", "--view --team-id --team --comment-id --page --limit --version")
	user(string(mainCommandContext)+" get", "--work --team-id --team --workspace --include --comments-limit --budget-chars --known-digest", "--digest")
	materialFlags := "--work --team-id --workspace --idempotency-key"
	user(string(mainCommandResource)+" add-link", materialFlags+" --url --title", "--dry-run")
	user(string(mainCommandResource)+" remove-link", materialFlags+" --link-id", "--dry-run")
	user(string(mainCommandResource)+" upload", materialFlags+" --file", "--dry-run")
	user(string(mainCommandResource)+" delete", "--work --team-id --team --workspace --file-id --version", "--confirm", "--status")
	user(string(mainCommandResource)+" download", "--work --team-id --team --workspace --file-id --output", "--overwrite")
	for _, root := range []mainCommand{mainCommandResource, mainCommandRepo} {
		user(string(root)+" list", "--work --team-id --team --workspace --locator-version")
	}
	for _, sub := range []string{"list", "show"} {
		user(string(mainCommandThread)+" "+sub, "--limit --cursor --work --workspace --team-id --team")
	}
	user(string(mainCommandAgents)+" list", "--work --workspace --team-id --team --cursor")
	user("agents start", "--agent-name --work --workspace --team-id --message --idempotency-key", "--dry-run", "--confirm", "--via-comment")
	user("agents send", "--work --workspace --team-id --message --thread-id --assignment-id --run-id --idempotency-key", "--dry-run", "--confirm")
	user("agents stop", "--work --workspace --team-id --thread-id --assignment-id --run-id --idempotency-key", "--dry-run", "--confirm")
	user(string(mainCommandAgents)+" show", "--work --workspace --team-id --team")
	user(string(mainCommandAuth)+" login", "", "--browser")
	delete(result[len(result)-1].Values, "--auth-origin")
	user(string(mainCommandAuth)+" repair", "", "--restart")
	user("auth link", "", "--restart")
	for _, sub := range []string{"status", "logout"} {
		user(string(mainCommandAuth)+" "+sub, "")
	}
	user(string(mainCommandWhoami), "")
	user(string(mainCommandAuth)+" "+string(authCommandTransfer), "", "--repair", "--restart")
	user(string(mainCommandCapabilities), "")
	result = append(result, clicompletion.Command{Path: "setup", Flags: []string{"--help", "-h", "--check"}, Positionals: func(previous []string) []string {
		if len(previous) != 0 {
			return nil
		}
		return setupProviderNames()
	}})
	user("project trash", "--workspace --expected-updated-at --idempotency-key", "--dry-run", "--confirm", "--ack-milestone-deletion")
	user("project create", "--return-component-data --attributes --workspace --title --idempotency-key", "--dry-run", "--confirm")
	user("project edit", "--metadata-description --return-component-data --input-format --return-content --add-member --remove-member --add-label --remove-label --attributes --workspace --title --description --description-file --expected-body-revision --expected-updated-at --end-date --timezone --idempotency-key --start-date", "--dry-run", "--confirm", "--clear-end-date", "--clear-start-date", "--clear-metadata-description")
	user("project restore", "--workspace --expected-updated-at --idempotency-key", "--dry-run", "--confirm")
	user("project archive", "--workspace --expected-updated-at --idempotency-key", "--dry-run", "--confirm")
	user("milestone delete", "--workspace --expected-updated-at --idempotency-key", "--dry-run", "--confirm", "--ack-milestone-deletion")
	user("milestone create", "--return-component-data --attributes --workspace --title --project-id --idempotency-key", "--dry-run", "--confirm")
	user("milestone edit", "--metadata-description --return-component-data --project-id --input-format --return-content --add-member --remove-member --add-label --remove-label --attributes --workspace --title --description --description-file --expected-body-revision --expected-updated-at --end-date --timezone --idempotency-key", "--dry-run", "--confirm", "--clear-end-date", "--clear-metadata-description")
	user("milestone restore", "--workspace --expected-updated-at --idempotency-key", "--dry-run", "--confirm")
	user("milestone archive", "--workspace --expected-updated-at --idempotency-key", "--dry-run", "--confirm")
	user(string(mainCommandDoctor), "--request-id", "--check-api", "--usage")
	user(string(mainCommandUpdate), "--channel", "--check")
	result[len(result)-1].Values["--channel"] = []string{"staging", "latest"}
	for i := range result {
		if (strings.HasPrefix(result[i].Path, "work ") && !strings.HasPrefix(result[i].Path, "work options ") && result[i].Path != "work list" && result[i].Path != "work mine" && !slices.Contains([]string{"work templates", "work template get", "work move", "work batch", "work receipt", "work delete", "work delete-preview", "work create", "work update", "work start", "work done", "work archive", "work restore"}, result[i].Path)) || result[i].Path == "context get" {
			result[i].Values["--locator-version"] = []string{"1", "2"}
		}
	}
	// Generator options are deliberately independent of user settings.
	result = append(result, clicompletion.Command{Path: string(mainCommandCompletion), Flags: []string{"--help", "-h", "--json", "--no-input", "--no-color"}, Values: map[string][]string{"--format": {"text", "json"}}, Positionals: func(previous []string) []string {
		if len(previous) == 0 {
			return completionShells
		}
		return nil
	}})
	result = append(result, clicompletion.Command{Path: string(mainCommandVersion)})
	slices.SortFunc(result, func(a, b clicompletion.Command) int { return strings.Compare(a.Path, b.Path) })
	return result
}
