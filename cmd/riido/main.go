package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/teamswyg/riido-daemon/internal/cliconfig"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func main() {
	userauth.SetClientVersion(binaryVersion)
	if runAuthorizationChild(os.Args[1:]) {
		return
	}
	cliconfig.UseInstalledChannel(currentInstallChannel())
	if err := runWithUsage(os.Args[1:]); err != nil {
		var reported reportedExit
		if errors.As(err, &reported) {
			os.Exit(reported.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "riido:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	noteNoColor(args)
	if len(args) < 1 {
		// A person typing just `riido` gets the home screen; scripts keep usage+exit 1.
		if term := humanTerminal(os.Stdout); term.Interactive {
			return runHome(os.Stdout, term, homeServer(defaultContextIO()))
		}
		printRootUsage()
		return fmt.Errorf("missing command")
	}
	if args[0] == "--help" || args[0] == "-h" {
		if term := humanTerminal(os.Stdout); term.Interactive && len(args) == 1 {
			printFriendlyHelp(os.Stdout, term)
			return nil
		}
		printRootUsage()
		return nil
	}
	if args[0] == "help" {
		return runHelp(os.Stdout, args[1:])
	}
	if args[0] == "--version" || args[0] == "-v" {
		return runVersion(nil)
	}
	if handled, err := runFriendlyCommandHelp(args); handled {
		return err
	}
	switch mainCommand(args[0]) {
	case mainCommandMwsd:
		return runMwsd(args[1:])
	case mainCommandTask:
		return runTask(args[1:])
	case mainCommandServe:
		return runServe(args[1:])
	case mainCommandAPI:
		return runAPI(args[1:])
	case mainCommandBridge:
		return runBridge(args[1:])
	case mainCommandClaudePermissionMCP:
		return runClaudePermissionMCP(args[1:])
	case mainCommandDaemon:
		return runDaemon(args[1:])
	case mainCommandVersion:
		return runVersion(args[1:])
	case mainCommandWorkspace:
		return runWorkspace(defaultContextIO(), args[1:])
	case mainCommandConfig:
		return runConfig(defaultContextIO(), args[1:])
	case mainCommandCompletion:
		return runCompletion(defaultContextIO(), args[1:])
	case mainCommandJob:
		return runJob(defaultContextIO(), args[1:])
	case mainCommandRun:
		return runRecordCommand(defaultContextIO(), args[1:])
	case mainCommandSession:
		return runExternalSession(defaultContextIO(), args[1:])
	case mainCommandComment:
		return runComment(defaultContextIO(), args[1:])
	case mainCommandWork:
		return runWork(defaultContextIO(), args[1:])
	case mainCommandThread:
		return runThread(defaultContextIO(), args[1:])
	case mainCommandRepo:
		return runRepo(defaultContextIO(), args[1:])
	case mainCommandResource:
		return runResource(defaultContextIO(), args[1:])
	case mainCommandContext:
		return runContext(defaultContextIO(), args[1:])
	case mainCommandAgents:
		return runAgents(defaultContextIO(), args[1:])
	case mainCommandSprint:
		return runSprint(defaultContextIO(), args[1:])
	case mainCommandBacklog:
		return runBacklog(defaultContextIO(), args[1:])
	case mainCommandIntake:
		return runIntake(defaultContextIO(), args[1:])
	case mainCommandInbox:
		return runInbox(defaultContextIO(), args[1:])
	case mainCommandDocument:
		return runDocument(defaultContextIO(), args[1:])
	case mainCommandMeeting:
		return runMeeting(defaultContextIO(), args[1:])
	case mainCommandAuth:
		return runAuth(defaultContextIO(), args[1:])
	case mainCommandWhoami:
		return runWhoami(defaultContextIO(), args[1:])
	case mainCommandProject, mainCommandMilestone:
		return runProjectManagement(defaultContextIO(), args[0], args[1:])
	case mainCommandSetup:
		return runProviderSetup(defaultContextIO(), args[1:])
	case mainCommandDoctor:
		return runDoctor(defaultContextIO(), args[1:])
	case mainCommandCapabilities:
		return runCapabilities(defaultContextIO(), args[1:])
	case mainCommandUpdate:
		return runUpdate(defaultContextIO(), args[1:])
	default:
		if handled, err := friendlyUnknownCommand(args[0]); handled {
			return err
		}
		printRootUsage()
		return fmt.Errorf("unknown command: %s", args[0])
	}
}
