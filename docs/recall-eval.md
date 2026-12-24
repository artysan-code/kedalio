# Recall evaluation

`core/cmd/kedalio-recall-eval` asks a copy of the memory a file of questions and scores what `memory_recall` answers:
where each expected page came back, and per mode the hit rate, the mean reciprocal rank (MRR), the share of questions
whose best expected page is first, and the noise (returned pages the question lists in `not`). The scoring is
`core/recalleval`, pure functions over made-up data in its tests. Two runs over the same copy, questions and vectors
give the same JSON, byte for byte: nothing in it depends on the clock or the machine.

## What it guarantees

- **The data folder is never opened.** `core.db` (with `core.db-wal` and `core.db-shm` if present) and `kek` are copied
  into a fresh temporary folder, which is opened and deleted at the end. Opening a database writes (the log, the
  migrations); the folder you pass is left byte for byte as it was.
- **The answers are the tool's.** Each question is a `tools/call` of `memory_recall`, sent in process to the connector's
  HTTP handler (no port is opened). So the answer is what production gives for the same query and mode, including the
  fallback the connector adds when recall finds nothing relevant (the search's best three, scored as `nearest` after the
  pages and the related ones), and the vault's masking.
- **The core is opened as `core/instance` opens it** (key from `kek`, the same migrations, the tasks' groups), but no
  background work starts: no embedding lane, no neighbour refresh, no backups. The key and the recovery code are never
  printed; an instance that is locked is refused, the tool never asks for a code.
- **Meaning comes only from a vectors file.** The query's vector is the stored one for the exact query text; any other
  text is an error inside the search, which leaves the meaning lane out for that query and is listed in
  `missing_vectors`. With no `-vectors` the run is words only, and says so in the summary and the JSON (`vectors`).
- **The clock can be pinned.** `-now` pins the clock `memory_recall` uses for questions of time (`Config.Now` of the
  connector); the output says whether it was pinned. Without it, such questions follow the real clock and two runs on
  different days may differ.

## Questions file

```json
{
  "questions": [
    { "q": "who looks after the plants", "expect": ["people/alice.md"], "not": ["notes/example.md"] },
    { "q": "invoices of the studio", "expect": ["people/bob.md"], "mode": "search" }
  ]
}
```

`expect` are the pages the answer should hold, `not` the ones that were noise before. `mode` (`recall` or `search`) is
optional: without it the question runs in every mode asked for with `-mode`; with it, only in that one. Ranks are
counted from 1 over the answer's order: for recall the pages in full, then the related ones, then the nearest; for
search the results. A document of a collection takes its place too, as `doc:<id>`: search's limit counts it, so the
pages after it rank where the tool shows them. A question of time is searched without its time words, so its vector is the one of what remains:
if it is missing, the run lists the text under `missing_vectors`, and you add it to the vectors file by hand.

`kind` is optional too and says what the question is about, so a change is judged on the questions it is meant for:
`update` (the answer changed over time and the current one is expected), `time` (it asks about a moment or a period), or
`none` (the memory has no answer, so `expect` is written `[]`). Any other value is an error when the file is read. The
summary and the JSON add the totals of `update` and `time` per mode (`kinds` in the JSON), laid out like the totals
above. A `none` question is totalled apart (`none` in the JSON) and left out of the totals above, so it moves no hit
rate or MRR: it passes when no page comes back as an answer (the pages in full and the related ones for recall, the
results for search; the nearest fallback is not an answer), and the totals count `passed` and `answered`. The questions
that return pages are listed under `returned` in the JSON. A file with no kinds gives the same output as before.

`answer` is optional: words copied from the pages, any one of which answers the question. The run then says, per question
(`shown`) and in the totals, whether the text the client was handed holds them. A page that came back cut before its answer,
or as a title, is a hit and is not shown: this is the number closest to what an assistant can say after one call. `chars` is
the length of an answer as sent, so a change that shows more is weighed against what it costs.

## Running it

```sh
cd core && go run ./cmd/kedalio-recall-eval \
  -data <folder with core.db and kek> -questions <questions.json> \
  -vectors <vectors.json> -mode both -now 2026-01-01T00:00:00Z -json <out.json>
```

| Flag                                                   | Meaning                                                                                       |
| ------------------------------------------------------ | --------------------------------------------------------------------------------------------- |
| `-data`                                                | a folder with `core.db` and `kek`: it is copied, never opened                                 |
| `-questions`                                           | the questions file                                                                            |
| `-vectors`                                             | JSON map query text to vector; none: words only                                               |
| `-mode`                                                | `recall`, `search` or `both` (default)                                                        |
| `-now`                                                 | RFC 3339; pins recall's clock (default: not pinned)                                           |
| `-budget`, `-limit`                                    | recall's token budget (2000), search's limit (10)                                             |
| `-weights`                                             | override recall's weights, `Name=value,...` (see below)                                       |
| `-sweep`                                               | weight by weight report (see below)                                                           |
| `-testdata`                                            | the fictional memory in place of `-data` (see below)                                          |
| `-json`                                                | write the full result: totals per mode, ranks per question, the meaning lane's notes          |
| `-embed-model`                                         | the model the stored chunks were embedded with (required with `-vectors` and `-make-vectors`) |
| `-as-of`                                               | `YYYY-MM-DD`: ask as the memory was at the end of that day (`asof` on in the copy)            |
| `-timing`                                              | time the run: cold snapshot build, warm questions, peak memory (VmHWM)                        |
| `-zone`, `-language` (a code or name, as for the core) | override what the copy stores (a database that stores none is read as English, `Europe/Rome`) |

It prints a short summary (vectors used or not, whether `now` was pinned, the totals per mode) and exits 1 only on an
error, never on a miss.

The embedding model name must be the one the copy's chunks carry: chunks embedded by another model count as not
embedded and the meaning lane is dropped, as in production.

## The memory as it was on a day (2026-12-16)

`-as-of D` builds the snapshot of day D (`core/memory/asof.go`) and asks each question through the tool with `as_of: D`; the
answers are words only (a past day has no vectors), so compare a run with the same `-as-of` of today, not with a run that
has vectors. With `-testdata` and today's date the totals equal the live run's, question by question. Measured with `-timing`
on the frozen copy of 2026-12-07 (4.7k live pages, 184 MB), 60 questions, one process, on the owner's computer:

| D                     | pages in the snapshot             | cold build                | warm question (median / p95) | peak memory (VmHWM)  |
| --------------------- | --------------------------------- | ------------------------- | ---------------------------- | -------------------- |
| the copy's own day    | 4684                              | 1.07 s                    | 21.5 ms / 49.6 ms            | 67 MB (26 MB before) |
| 30 days back          | 2183                              | 0.48 s                    | 11.7 ms / 29.0 ms            | 55 MB                |
| 60 days back          | 428                               | 0.09 s                    |                              | 47 MB                |
| 180 and 365 days back | none: the first revision is later | refused, nothing kept yet |                              |                      |

The peak is the whole process, the copied database and the question files included. A build costs time in proportion to the
text kept, so a longer-lived memory will cost more: the cache builds a day once and keeps two.

## Why a page came in or stayed out

`-trace` asks recall (not search) to say what it did with each page, and adds it to the JSON as `trace` on each recall
question. An event is a stage (`search`, `name`, `prune:partial`, `prune:stranded`, `prune:floor`, `focus`, `lift`,
`window`, `rank`, `full`, `near`, `related`), a page, what happened (`seed`, `dropped`, `added`, `changed`, `ranked`, `full`,
`near`, `related`, `skipped`, `stopped`) and a detail: the seed weight a stage took away, the position and activation the ranking
gave, the budget a page did not fit, the line limit that closed the list. At most 400 events a question; the ranking
lists its best 30. The summary adds, for each recall question whose best expected page is not first, what happened to that
page and which pages came in full. The answers are the same with or without `-trace`; the connector never traces
(`memory.RecallOptions.Trace` is set only by this tool, through `mcp.Config.RecallTrace`).

## What was tried on the order (2026-12-16)

On the frozen copy of 2026-12-07, with the real set's seven doubtful expectations re-judged blind (agents that saw the
question and the pages, never recall's answers: five pages were wrong, two partial), recall gave on the corrected real
set MRR 0.603, rank-1 47.4% (0.322 and 21.1% with the old expectations: the old set, not the code, was most of the gap).
Candidates, each run on the fictional, the hand-written and the real set; one stays only if it moves an answer up and none down:

| change                                                                            | result                                                                                                                 |
| --------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| `SeedBoost` 0.3: a page the search found counts up to 30% more by its seed weight | kept: 4 answers up, none down (0.45 and over move one down)                                                            |
| `TitleBonus` 0.8 (was 0.3): a title that holds the query's words counts more      | kept: 4 up, none down (0.6 to 1.0 the same, 1.2 one down)                                                              |
| at most 1, 2 or 3 pages of a folder in full                                       | taken out: 1 moves 3 answers down (one up); 2 and 3 move none on the hand-written and real sets                        |
| order by a blend of seed weight and activation (0.2 to 0.8)                       | taken out: up to 9 answers up on the fictional set, but 1 to 5 down on the others (a page only the graph brings falls) |
| the share of the query's words the page holds, as a boost                         | taken out: 1 to 3 answers down                                                                                         |

`SkillBoost` 0.5 (2026-12-16): a general question asked from a new project put a skill page behind the project's pages, because
nothing links to the skill while the project's pages pass each other activation (the search had the skill first, at weight 1.00).
The page of the skills area the search found now counts up to 50% more by its seed weight. On the fictional set (invented skill
page; three questions on it and two about the project that also hold the skill's words) 3 answers moved up and none down; the
two about the project stay first. With `-weights SkillBoost=...`: 0.1 and 0.2 fix one of the three, 0.3 two, 0.4 to 0.8 all three,
and none is worse at any of them. On the hand-written and the real set (frozen copy of 2026-12-07, also with a competence page
written into a copy) the JSON is byte for byte the same. Known edge: a question about the project that is itself a status question
for the skill («how many vans have a tracker light that stays red») puts the skill first, as the search does; only the project's
name in the question holds the project first.

With both kept (5 answers up, none down): fictional MRR 0.682 to 0.703, hand-written unchanged, real corrected 0.603 to 0.620; rank-1 on the real
set did not move (47.4%): the pages ahead of the expected one are mostly the project's hub or its sibling pages.

## Whether the answer is in the text (2026-12-24)

Until now the questions said which page should come back. Asked whether the words that answer were in the text, the same
recall did much worse: on a copy of a real memory the right page was in the answer 8 to 9 times in 10, its words 5 to 7. The
pages past the first ones came as a title, and the budget was spent on text that was counted and never sent (each related
page's opening and how it was reached): 3,800 characters of the 8,000 allowed.

The questions: 84 with an answer and 30 without, written by agents that read the pages and never saw recall, each in a
person's words and as the query an assistant would send. Half of them were put aside and asked when the code was final, then
once more after a review found bugs in it (an excerpt that could loop, among others); no weight was chosen on them:

| the half put aside, 42 with an answer, 15 without   | before        | after           |
| --------------------------------------------------- | ------------- | --------------- |
| the words that answer were in the text, person      | 45.2%         | 76.2% (+13, -0) |
| the same, assistant's query                         | 54.8%         | 73.8% (+8, -0)  |
| MRR, person / assistant                             | 0.663 / 0.681 | 0.694 / 0.701   |
| «nothing relevant» about a subject it does not hold | 1 and 2 of 7  | 6 and 6 of 7    |
| «nothing relevant» about something it holds         | 3 and 1 of 42 | 1 and 0 of 42   |
| characters an answer                                | 3,339 / 3,540 | 3,606 / 3,446   |

Two judges the weights were not chosen on (the floor's were, on the first). LongMemEval (S, cleaned, MIT; 500 questions, each
with its own 48 chats, a chat a page, user turns only; 419 questions scored as its own script does): recall_any@5 94.7 to
96.4, recall_all@5 85.9 to 89.3, the evidence itself in the text 86.9% to 91.9%, 4% shorter; a reader that sees only that
text answered 58 of 84 questions instead of 53 (ten up, five down: not enough to call). And 60 real queries of assistants, where
a judge that did not know which answer was which liked the new one 29 times, the old one 22, neither 9: not enough to call
either. With `PageChars` 1500 and `NearChars` 1800, where more short pages come whole, it was 29 to 14. On 160 other real queries
(2026-12-25) the same judge liked the final code 85 times and 1.14.0 40 (33 neither, 2 answers the same); and the final code with
those two weights 67 times against 5 without them (53 neither, 35 the same), for 303 characters more in the middle answer.

What moved it, each step on the working half:

- One page in full, then three with their words (`PassageMax`): a short page whole, a longer one by the passage the search
  found. With the steps below, the words shown go from 60.7% to 71.4% (both forms), 13 up and 4 down, in 3,540 characters instead
  of 3,800. The larger pack (`PageChars` 1500, `NearChars` 1800) shows 73.8% in 3,810, and needs a higher cap in `core/mcp/size_test.go`.
- The floor on rare words and nearness together (`FloorMeaning`, `FloorRare`, `FloorShare`). The floor before said «nothing
  relevant» only when no page held 60% of the words, or one of them in its title: common words let everything through,
  and a long question said in other words than the page's was refused. On LongMemEval it hid 46 answers of 470, now 4; with words
  alone, as an installation with no model runs, 219 and now 17. It is a trade: asked of another question's chats, where
  nothing answers, recall now says so 182 times in 500 instead of 332. A question about something the memory does hold,
  asking for what no page says, still gets its pages: no signal of a search tells them apart, the reader has to.
- Those three pages chosen half by the search's own order (`NearSearch`): a page only the meaning found, that no link joins
  to a stronger one, was dropped. No answer lost, LongMemEval any@5 up 1.
- The named project's live page over its archive and the know-how (`ProjectBoost`, `ArchiveShare`, `SameSubject`), on a copy
  given 137 archived old versions and 14 pages of know-how: 4 answers up, none down. The archive gives way only to a live page
  on its subject: when any live page of the project was enough, 20 answers that live only in an archive fell from the first
  place 11 to 14 times to 1 to 3; now 10 to 13.

Tried and taken out: a lower share for a project's history (a right answer lost the first place in both its forms: «why did we
decide» is answered there); a longer list of function words (one answer lost in both its forms, words-only LongMemEval down); the
passage chosen by nearness alone (six answers lost); a page's folders counted among its words (nothing moved); two or three
passages inside the page in full (nothing moved); no pruning of unlinked pages (`Strong` 0: ten answers down, five up).

Pages cut in pieces by the nightly upkeep: with 214 of the 291 pieces put back into the 102 pages they came from and the same 84
questions, the right page came first 61% of the times instead of 55%. With the recall of before, the pieces showed the answer
more often (55% to 41%), because a long page was cut at its opening; with this one it is 73% to 71%, and the reason to cut a
page is gone.

A page too long to come whole is cut at its opening, and what replaced a fact is often at its end: on five invented pages of 40
notes, asked with the queries a model wrote, 1.14.0 handed over the old fact alone 5 times. A line past the cut that says as much
of the question as any line shown now comes too, when what leaves the opening for it says nothing of the question: the new fact is
there 3 times in 5, and no real question loses its answer (without that condition one did).

That was too kind a test. On 40 cases written blind (24 where a later line replaces the first, 16 where the first still holds;
two queries each, a page of 32 notes) 1.14.0 handed over the new fact 5 times in 48 and the later line only 9: who writes that a
thing changed seldom says its words again. But those packs were 1,700 characters of 8,000, so the page that leads now takes the
room the pages after it leave (`roomLeft`, never past `PageChars` + `NearChars`): 43 in 48, 41 with pages of 62 notes, and the facts
that still hold 29 in 32 (26). On the working half of the real questions two answers more, none lost, for 293 characters more in
the mean answer. With that room, a rule that knows the later line by the words of the old one added nothing, and was taken out.

## Another form of a word (2026-12-24)

With words alone, «Marta è allergica alle noci» was not found by «allergie», «allergia» or «noce», nor «allergic» by
«allergies»: asked to propose a dessert, an assistant searched exactly so and proposed one with nuts. A word the memory does
not hold as it is written is now looked for in the other forms it does hold (`core/memory/words`: the endings one root takes in
turn, by language, with the length its root must have). A word the memory does hold is searched as before, so a question made of
such words gets the answer it got. Nothing changes in the database: the forms are read from the index's own words.

The data is invented, written by agents that did not see the rules: for each of the six languages 130 pairs of words, 30 facts
and 80 questions that reach their fact only by another form, or are about none. Half was put aside.

| words only, the half put aside                   | before 2026-12-24 | after the floor | with the forms |
| ------------------------------------------------ | ----------------- | --------------- | -------------- |
| the fact is found (180 questions, 30 a language) | 7                 | 26              | 135            |
| nothing said of what is not there (60 questions) | 60                | 58              | 57             |

By language: Italian 27 of 30, Portuguese 25, Spanish 22, English 21, German and French 20 (compounds, as in «Pilzgericht», and
other derived words are not joined). Of the pairs, 200 of 240 forms of one word are joined and 13 of 150 look-alikes
(«porto» and «porta» are not, «mobile» and «mobilità» are). Synonyms («intolleranze») still need a model.

On the real memory's 84 questions, each in two forms, one answer is lost (its page went from the passages to the titles: the person's line above is 73.8% with the forms) and with words alone two are, one is won; on the made-up memory search moves three answers up and none down, recall one more page is found. Tried and
taken out: every word widened (14 of 84 answers lost or lowered), the forms as a list of their own beside the words (131 found
of the working half instead of 150), the forms weighed less than the word in the floor, the most common forms left out.

## The fictional memory, and the weights

`core/recalleval/testdata` is a made-up memory for alice (72 pages, one markdown file per page whose path under
`memory/` is the page's path) and `questions.json` (62 questions: plain, paraphrased, multi-hop, with `not`
distractors). `go test ./...` asks it with words only and fails when recall falls under the floors in
`core/cmd/kedalio-recall-eval/testdata_test.go` (the measured values are in that comment). To look at it by hand:

```sh
cd core && go run ./cmd/kedalio-recall-eval -testdata recalleval/testdata -json out.json
cd core && go run ./cmd/kedalio-recall-eval -testdata recalleval/testdata -weights Damping=0.3,Seeds=20
cd core && go run ./cmd/kedalio-recall-eval -testdata recalleval/testdata -sweep
```

`-weights` takes the names of the fields of `memory.RecallWeights`; the rest keep their defaults. `-testdata` takes a folder with
`memory/<page path>.md` and `questions.json`, builds the memory from it and pins the clock; words only. `-sweep` runs recall (only
recall mode: search does not read the weights) again with each weight at x0, x0.5 and x1.5 and prints a row per weight and value with the change of hit rate, MRR, rank-1 share and noise against the
baseline, and `changed`: the answers whose ranks or noise differ. The last line names the weights that moved no answer
on this question set. `-weights` and `-sweep` work the same with `-data` (a real memory). The weights are
`memory.RecallWeights`, set through `memory.RecallOptions.Weights` (nil: the defaults); the connector's tool arguments
do not change.

## Owner-only steps: a real memory

Nothing here is in the repository: the data is the owner's, and stays in a folder outside the repository.

1. **Restore a backup copy** into a new folder outside the repository, with `core/cmd/kedalio-restore`. The store's
   credentials and the recovery code (which checks the copy's tag) come from the environment (`BACKUP_S3_ACCESS_KEY`,
   `BACKUP_S3_SECRET_KEY`, `KEDALIO_RECOVERY_CODE`), never from flags:

   ```sh
   cd core && go run ./cmd/kedalio-restore -endpoint <store address> -bucket <bucket> -to <a new folder outside the repository>
   ```

   The copy is encrypted and comes without its key.
2. **Supply the `kek`**: put the instance's key file, named `kek`, in that folder, from where the owner keeps it. It
   must be the key of the same instance, or the run refuses with a plain message.
3. **Make the vectors once.** Questions' vectors come from the embedding model the core uses: the llama.cpp image pinned
   in `deploy/coolify/core.yaml` (service `embed`, with the model and the settings it lists there). Start that image
   with the same command and the model's cache in a folder outside the repository, publish its port on the loopback,
   and:

   ```sh
   cd core && go run ./cmd/kedalio-recall-eval -make-vectors -questions <questions.json> \
     -vectors <vectors.json> -embed-url http://127.0.0.1:<port> -embed-model bge-m3-q8
   ```

   It calls `/v1/embeddings` once per distinct question and writes the file; nothing else ever calls a model. Stop the
   container after. Keep the questions and the vectors file with the data, not in the repository. Make them again only
   when the questions change or the model does.
4. Run the evaluation as above. Compare the JSON of two code versions (a ranking change, a floor) question by question.
