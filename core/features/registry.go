package features

// Registry is every optional feature of this core, in one place. Memory, tasks and projects are always on and are not
// listed. A feature is added here as one entry (its own line, so that two additions merge without a conflict); it is off
// until the owner turns it on, and while off it shows in no tool list and no instructions.
var Registry = []Feature{
	{Name: "reminders", Line: "An open task comes back with a recall that talks about what the task is about, at most three.", Instruction: "While reminders is on, a memory_recall answer may carry reminders (open tasks about the pages it returned): tell the owner about them, do not act on them unasked."},
}
