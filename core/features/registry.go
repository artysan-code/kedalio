package features

// Registry is every optional feature of this core, in one place. Memory, tasks and projects are always on and are not
// listed. A feature is added here as one entry (its own line, so that two additions merge without a conflict); it is off
// until the owner turns it on, and while off it shows in no tool list and no instructions.
var Registry = []Feature{}
