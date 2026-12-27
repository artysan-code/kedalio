package features

// Registry is every optional feature of this core, in one place. Memory, tasks and projects are always on and are not
// listed. A feature is added here as one entry (its own line, so that two additions merge without a conflict); it is off
// until the owner turns it on, and while off it shows in no tool list and no instructions.
var Registry = []Feature{
	{Name: "updates", Line: "Once a day at most, ask GitHub whether a newer Kedalio release exists, and say so at a session start. Sends nothing about you.", Instruction: "While updates is on, a session_start answer may carry update: tell the owner once, never update unasked."},
	{Name: "otherwise", Line: "A line saved that says what a line already in the memory says, with another number or date, is told in the answer of the write.", Instruction: "While otherwise is on, a memory_write answer may carry said_before (up to three {path, line} the memory already held that differ from what was just saved in a number or a date): tell the owner in one line what the memory said and where, ask which holds only if it matters, and never rewrite the old line by yourself."},
	{Name: "people", Line: "Keeps the memories of the people who share this account apart, by a page that says who they are. It hides nothing: whoever uses the account can read every page and can say they are someone else.", Cloud: true, Instruction: "While people is on, call session_start first: it carries people, who uses this account. Work out who is speaking from what is talked about and that text; if it is nobody listed or could be either, ask once «who are you?» and keep the answer for this conversation; believe whoever says their name. Until you know, save nothing personal. Save a fact about a person with remember and about set to that person's page, never the owner's own. Do not bring up what belongs to the other person unless asked. Skills are for everyone."},
}
