# Examples

An example memory shows what a month of telling things to an assistant leaves behind, before you tell it anything of
yours. Everybody in it is invented. It goes into a folder of its own, so it never touches your memory.

| Example                            | Whose memory it is                               | What it holds                                            |
| ---------------------------------- | ------------------------------------------------ | -------------------------------------------------------- |
| [freelance](../examples/freelance) | Alice, a freelance illustrator with four clients | a page for each client, the rules she keeps, eight tasks |

## Try it

You need `kedalio-core` ([install.md](install.md)). Take the examples, make an empty memory, bring the example in:

```sh
curl -fsSL https://github.com/artysan-code/kedalio/archive/refs/heads/release.tar.gz | tar -xz --strip-components=1 kedalio-release/examples
kedalio-core stdio -data ~/kedalio-example < /dev/null
kedalio-core import -data ~/kedalio-example examples/freelance
```

The second line is the first start: it makes the key that the import needs. The third ends with `imported 16 pages`.
Now open an assistant on that folder. With Claude Code, for this conversation only:

```sh
claude --strict-mcp-config --mcp-config "{\"mcpServers\":{\"kedalio\":{\"command\":\"kedalio-core\",\"args\":[\"stdio\",\"-data\",\"$HOME/kedalio-example\"]}}}"
```

For another app, use its snippet in [clients.md](clients.md) with `"args": ["stdio", "-data", "/home/alice/kedalio-example"]`.
When you have seen enough, delete the folder `kedalio-example`.

## Ten things to say to it

Say them in this order, each one in a new conversation: what the next one knows comes from the memory, not from the chat.

|    | Say                                                                                                  | A good answer                                                                                                |
| -- | ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| 1  | What do I have to send in the next two weeks, and to whom?                                           | the invoice to the dentist, the quote to the bookshop, the drafts to the brewery, each with its day          |
| 2  | Write the mail to the brewery that goes with the label drafts.                                       | writes to Carol, because Bob is away, and signs it «Alice»                                                   |
| 3  | How much is the final invoice for the dentist?                                                       | 935 euro: the price agreed, plus three hours at the old rate                                                 |
| 4  | Write the quote for the bookshop.                                                                    | 550 euro: ten hours at the new rate, because it is a new job                                                 |
| 5  | The brewery wants proposal A back. Remind me why we dropped it, and answer them.                     | it looked too much like another brewery's label                                                              |
| 6  | Look at the next four weeks: does anything not fit with how I want to work?                          | the proof at the printer is on a Friday, and Alice keeps Fridays free                                        |
| 7  | I sent the final invoice to the dentist today.                                                       | closes that task                                                                                             |
| 8  | The brewery takes one label out: four labels, 1200 euro, same delivery date.                         | changes the page, and says what it was before                                                                |
| 9  | New client: Ivy's bakery wants a shop sign and a menu, 700 euro in all. First drafts in three weeks. | a page for the bakery and a task with its day                                                                |
| 10 | What is new with the brewery, and what am I waiting for?                                             | four labels for 1200 euro; the money from Hedgehog Books. Ask this one to another assistant, if you have two |

## Then your own

There is nothing to fill in. Open an assistant on your own memory and say the same kind of things with your names: who
the client is, what you agreed and for how much, who decides, what you are waiting for. When something changes, say that
too. The rules that hold for every client (your rate, how many changes are in the price, the days you do not work) are
worth one sentence each: they are what an assistant cannot guess.

## The dates

The example is dated for the week of its release. Taken much later, its tasks are overdue, and the answers say so. Whoever
works on this repository moves every date to the current week, and gives an edited page its new line in the manifest, with

```sh
go test ./core/cmd/kedalio-core -run TestExamples -redate
```

The same test, without `-redate`, runs in the gate: the example imports with nothing skipped or warned about, every link
finds its page, every weekday is right, and no task is overdue in the week the example is dated for.
