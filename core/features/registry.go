package features

// Registry is every optional feature of this core, in one place. Memory, tasks and projects are always on and are not
// listed. A feature is added here as one entry (its own line, so that two additions merge without a conflict); it is off
// until the owner turns it on, and while off it shows in no tool list and no instructions.
var Registry = []Feature{
	{Name: "asof", Line: "memory_recall can answer from the memory as it was on a past day (words only, no collection documents).", Instruction: "memory_recall takes as_of (YYYY-MM-DD) in modes recall and search: the memory as it was at the end of that day, from its saved revisions, by words only and without collection documents; use it only when asked how things stood then, and say the day in the answer."},
}
