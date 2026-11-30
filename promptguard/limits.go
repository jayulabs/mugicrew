package promptguard

const (
	// StaticPromptBudget is a chosen guard against prompt bloat, not a
	// transport limit: the most bytes a prompt mugicrew authors (one with no
	// section that grows with the Workspace) may take. It began as tmux's cap
	// on one new-session command; the agent argv now rides a file hitl-run
	// reads, so that cap no longer binds the prompt.
	StaticPromptBudget = 16 << 10

	// ArgumentLimit is the largest single argument Linux passes to a new
	// process (MAX_ARG_STRLEN less the terminating NUL), which is how hitl-run
	// hands the prompt to the agent. A prompt that grows with the Workspace is
	// held to this real ceiling. Confirmed on the build machine: 131071 bytes
	// accepted, 131072 refused with "argument list too long".
	ArgumentLimit = 131071
)
