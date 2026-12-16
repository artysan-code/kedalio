# Bring what ChatGPT and Claude already know about you

`kedalio-core import-chat` reads what ChatGPT and Claude give you when you ask for your data and puts it in Kedalio's
**inbox**. Nothing becomes a page by itself: the inbox is where lines wait until you (or your assistant, with you) pick
what to keep. It works on the computer where Kedalio runs; a server reads the same files after you copy them there.

## 1. Get your data

- **ChatGPT, your conversations:** Settings, Data controls, Export data. An email arrives with a link, and the zip can be
  downloaded for a short time.
- **ChatGPT, what it saved about you:** Settings, Personalization, Memory, Manage. ChatGPT's own export does **not**
  carry the saved memories (see below): copy the list into a text file.
- **Claude, your conversations and projects:** Settings, Privacy, Export data (on the web or the desktop app, not the
  phone). You get a zip.
- **Claude, what it remembers about you:** Settings, the Memory section, Manage; copy the text into a file. Or ask
  Claude: «write every memory you have about me, one per line, with its date if you have one».

Treat these files as private: they hold everything you ever said. Do not put them in a repository or a shared folder.

## 2. Look first, then write

```bash
kedalio-core import-chat ~/Downloads/chatgpt-export.zip ~/Downloads/chatgpt-memories.txt
```

This **writes nothing**. It prints what it found, what it leaves out and why, how many lines are new, and a few
examples. When it looks right:

```bash
kedalio-core import-chat -write ~/Downloads/chatgpt-export.zip ~/Downloads/chatgpt-memories.txt
```

- A path is a zip, a folder, a `.json` file of the export, or a `.txt`, `.md` or `.csv` file of memories. Give as many as
  you like.
- `-chats N` brings the newest N conversations (50 by default; `-chats all` for every one, `-chats 0` for none). A
  conversation becomes one line: its title, its date, how many messages, and how it began. The memories are always all.
- `-source chatgpt` or `-source claude` says where a text file comes from when its name does not.
- It may run while an assistant is connected; it needs Kedalio to have started once (the assistant does that). Open a
  new session of the assistant afterwards, so that it sees the new lines.
- **The inbox is small on purpose** (about 1000 words: what waits there must be sorted, not pile up). A run fills it to
  about half, so that what your assistants save in passing still has room, memories first, and says how many wait. Sort
  the inbox (your assistant helps: what is worth keeping goes to pages, line by line as it stands), then
  `kedalio-core import-chat -clear` takes out the lines that now stand on a page (and `-clear -discard` the ones you chose
  not to keep, which do not come back), and the same command as before adds the next lines, never one it added before.
- If `kedalio-core` is not found by name, use the full path the installer printed.

## 3. What it never does

- **It does not write pages.** Every line goes to the inbox through the same rule check as any assistant's write (a fact, then where it comes from and a mark: `Prefers tea (ChatGPT memory, import:090d248d86eb)`), and
  carries the mark an ingest token's lines carry (`why: token: from import-chat, waits for the owner`): the nightly
  upkeep leaves such a line for you, because what a chat said is not something to act on unseen.
- **Secrets are left out and counted** (it catches what looks like one; a password said in an unusual way can get through,
  so look at the lines before you keep them). A line that holds a token of a known kind (a key, a JWT, a Bearer header), the
  password of an address, a password or key stated in words, or a value your vault holds is not brought; the preview
  says how many and of what kind, never the value.
- **Account data is not read** (`users.json`, `user.json`, settings, feedback, the export's own file list), nor
  attachments and `chat.html`. A link inside a folder is not followed.
- **Twice is once.** Each line carries a mark (`(import:…)`) and the command remembers what it brought. A second run adds
  nothing, even after you have moved the lines out of the inbox.

## What the files hold

Neither company publishes the layout of its export, and it changes. This is what the command reads, from what other
open projects and the help pages show; a shape it does not know is counted and left out, never guessed. If your export
differs, `-chats` and the preview tell you what was read.

- **ChatGPT zip.** `conversations.json` (older exports) or `conversations-000.json`, `-001.json`… (newer ones). Each
  conversation has a `title`, `create_time` and `update_time` (seconds since 1970), `current_node` and a `mapping` of
  nodes, each with a `parent`, its `children` and a `message` (`author.role`, `content.content_type`, `content.parts`).
  The command follows the branch from `current_node` up to the root, so a regenerated answer the person did not keep is
  not read, and uses the person's first message that is plain text. System text, custom instructions and tool output are
  not read.
- **ChatGPT saved memories** are not in the zip, by every account found; they are a list in the app, which you copy.
- **Claude zip.** `conversations.json` (each with `uuid`, `name`, `created_at`, `updated_at` and `chat_messages`, whose
  `sender` is `human` or `assistant`), `projects.json` (name, description, instructions; the documents are not read),
  `users.json` (not read) and, in some exports, `memories.json` with the text of Claude's memory (one text for
  conversations, one per project).
- **Claude's memory as text** is what its «export memory» gives: a block of lines, often with a date first.

Sources: OpenAI's help page on exporting data
(<https://help.openai.com/en/articles/7260999-how-can-i-export-my-data-from-chatgpt>) and on Memory
(<https://help.openai.com/en/articles/8590148-memory-faq>); Anthropic's help pages on exporting data
(<https://support.claude.com/en/articles/9450526>) and on importing and exporting memory
(<https://support.claude.com/en/articles/12123587-import-and-export-your-memory-from-claude>); the layout itself from the
format notes of third-party converters, which agree on `mapping`/`current_node` for ChatGPT and `chat_messages` for Claude
(<https://tomzxcode.github.io/llm-conversations-viewer/docs/formats>,
<https://difegam.github.io/chatgpt-to-markdown/explanation/export-format>,
<https://portable-ai-memory.pages.dev/providers/anthropic/>). Nothing here comes from a real person's export: the tests
use invented files.
