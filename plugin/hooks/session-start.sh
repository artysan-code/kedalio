#!/bin/sh
# Prints one context message for Claude Code: what the memory holds for this folder, asked of the core on this computer
# (`kedalio-core hook`), or the reminder alone when there is no core to ask (a server install) or no memory yet. The hook
# asks, not the assistant: told to call session_start it skips the call when a request looks small, and those are the
# requests that break a preference without knowing. No network, no secrets.
# Why on compact and clear too: the context is lost with the conversation.
# Where the core and the data are comes from the plugin's settings, which Claude Code gives its hooks under these names.
core=${CLAUDE_PLUGIN_OPTION_CORE_PATH:-}
data=${CLAUDE_PLUGIN_OPTION_DATA_DIR:-}
language=${CLAUDE_PLUGIN_OPTION_LANGUAGE:-}
if [ -n "$core" ] && line=$("$core" hook ${data:+-data "$data"} ${language:+-language "$language"} 2>/dev/null) && [ -n "$line" ]; then
  printf '%s\n' "$line"
  exit 0
fi
cat <<'EOF'
{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"Kedalio: at your first reply in a working folder, follow the session-start skill (call the Kedalio session_start tool with the folder's path and git remote) before other work; skip it for a quick question unrelated to a folder, unless Kedalio's instructions say that people is on, or if you already did it in this conversation. In every reply, look in Kedalio before you answer and save there what they tell you, as its instructions say, also when it comes in passing."}}
EOF
