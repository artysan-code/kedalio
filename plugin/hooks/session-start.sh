#!/bin/sh
# Prints one context message for Claude Code and nothing else: no network, no files read, no secrets.
# Why on compact and clear too: the reminder is lost with the conversation.
cat <<'EOF'
{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"Kedalio: at your first reply in a working folder, follow the session-start skill (call the Kedalio session_start tool with the folder's path and git remote) before other work; skip it for a quick question unrelated to a folder, or if you already did it in this conversation. In every reply, look in Kedalio before you answer and save there what they tell you, as its instructions say, also when it comes in passing."}}
EOF
