package features

// Registry is every optional feature of this core, in one place. Memory, tasks and projects are always on and are not
// listed. A feature is added here as one entry (its own line, so that two additions merge without a conflict); it is off
// until the owner turns it on, and while off it shows in no tool list and no instructions.
var Registry = []Feature{
	{Name: "asof", Line: "memory_recall can answer from the memory as it was on a past day (words only, no collection documents).", Instruction: "memory_recall takes as_of (YYYY-MM-DD) in modes recall and search: the memory as it was at the end of that day, from its saved revisions, by words only and without collection documents; use it only when asked how things stood then, and say the day in the answer."},
	{Name: "updates", Line: "Once a day at most, ask GitHub whether a newer Kedalio release exists, and say so at a session start. Sends nothing about you.", Instruction: "While updates is on, a session_start answer may carry update: tell the owner once, never update unasked."},
	{Name: "reminders", Line: "An open task comes back with a recall that talks about what the task is about, at most three.", Instruction: "While reminders is on, a memory_recall answer may carry reminders (open tasks about the pages it returned): tell the owner about them, do not act on them unasked."},
}
