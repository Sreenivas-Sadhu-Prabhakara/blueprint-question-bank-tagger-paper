# Blueprint Question-Bank Tagger &amp; Paper Generator

A free, single-binary tool for coaching, vocational and review centres. Import the questions you already
have, tag them by **topic, difficulty and Bloom's level**, then generate balanced papers to a **blueprint** —
with shuffled options, an answer key **derived from the shuffle**, questions from recent papers held back,
and a stored seed that reprints any paper exactly, years later.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in
one local JSON file. Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/).

**Read more:** <https://sreenivas-sadhu-prabhakara.github.io/blueprint-question-bank-tagger-paper/>

## What it does

A centre's question bank is its most valuable asset and it usually lives in forty Word files. Every test is
hand-built from them to a blueprint somebody keeps in their head. This tool does four things with that bank,
and the first two are the reason it is worth having.

### 1. The answer key is bound to the option, never to the letter

This is the defect the tool exists to make impossible. A bank that records *"the answer is C"* produces a
correct key right up to the moment somebody shuffles the options — and then it produces a confidently wrong
key for a whole batch, with nothing on the page to show anything is amiss.

Here, the correct answer is the **identity of the option** the author ticked. The printed letter is worked
out afterwards, from where that option landed in the shuffle. There is nowhere in the data model for a letter
to be stored as an answer, and a test shuffles a question across forty seeds and asserts the key still points
at the same words every time.

### 2. A blueprint that cannot be met is reported, never quietly fudged

Filling a blueprint is a constraint problem and sometimes it has no solution. The usual way to fail is to
fill what you can and say nothing. This tool reports, line by line:

```
Blueprint line              Wanted  Got  Short  In the bank  Held back  Why
Thermodynamics · hard            9    2      7            2          0  the bank holds only 2 question(s) tagged Thermodynamics · hard
```

The assignment is a **maximum bipartite matching** across the blueprint's lines, not a greedy fill, so a line
reported as short really is short. A greedy fill can take the only question a narrow line could have used and
then report a gap in the bank that does not exist — and a head of department would act on that false report.

A paper that is short **cannot reach the paper history** without somebody explicitly accepting it. When it
does, it prints stamped `INCOMPLETE` with every short line named on the candidate's own copy.

### 3. Recent repeats are avoided, and the cost of that is stated

Set a window — "nothing from the last three papers" — and those questions are held back. When the window is
what makes a blueprint unsatisfiable, the tool says so in those words:

> The no-repeat window is what makes this blueprint unsatisfiable. Allowing questions used in the last 3
> paper(s) would fill 2 of the 2 missing question(s). The trade-off is yours: widen the bank for those lines,
> relax the blueprint, or accept that 2 question(s) will be seen again by candidates who sat the recent papers.

It never quietly reuses an excluded question, and never quietly drops the constraint.

### 4. Every paper is reproducible

Each generation is seeded explicitly and the seed is stored on the paper, with a fingerprint of the bank it
was drawn from. *"Which paper did Batch A actually sit?"* has an answer: the stored paper reprints exactly,
and a replay from the seed says whether the bank has moved on since. Editing a question never changes a paper
already generated — each paper keeps its own snapshot of the wording and the printed option order.

## Who it's for

Academic teams at **coaching centres, vocational institutes, review centres and test-prep outfits** in India
and the Philippines — where the same four or five teachers write the questions, set the papers, print them
and mark them. It suits a bank of a few hundred to a few thousand questions: the size where one person can
still hold it in their head but no longer should.

## The named rules it implements

This tool implements **no statute and no regulation**. It cites one published source, for a vocabulary:

| Rule the tool implements | Source |
| --- | --- |
| The six cognitive levels — remember, understand, apply, analyse, evaluate, create | Revised Bloom's taxonomy, Anderson &amp; Krathwohl (2001). The parser also accepts the 1956 words (knowledge, comprehension, application, synthesis) and both spellings of "analyse". |
| The random sequence a seed produces | SplitMix64 (Steele, Lea &amp; Flood, 2014) with Fisher-Yates, both written out in `internal/qbank/rand.go` so a stored seed cannot stop reproducing its paper when a language version moves. A test pins the first five values from seed 0. |
| The CSV layout for importing and exporting a bank | **This tool's own.** No board publishes a question-bank file format and this is not an attempt to imitate one. It is defined in exactly one file, `internal/qbank/csvio.go`, and documented in the interface. |

There is **no shipped difficulty distribution and no recommended Bloom's mix** anywhere in this tool. Those
vary by board, by course and by the week of the term, and a plausible-looking default would be followed.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o blueprint-question-bank-tagger-paper .
./blueprint-question-bank-tagger-paper

# or run it straight from the source directory
go run .

# choose a different port or bank file
./blueprint-question-bank-tagger-paper -addr 127.0.0.1:8137 -data ~/question-bank.json

# run the tests
gofmt -l . && go vet ./... && go test ./...
```

Then open `http://127.0.0.1:8080/`. It binds to the loopback address, so it is not reachable from your
network unless you deliberately change `-addr`.

Start under **Import, export &amp; settings**: download the two-row template, put your questions in it, and
import it. Rows that cannot be read are reported with their line numbers and the rest of the file still
imports.

### The CSV layout

`id, topic, difficulty, bloom, marks, type, noshuffle, stem, options, answer, source, notes`

Options are separated by `|`. The answer is the letters of the options **in that row** — `A`, or `A|C` for a
multi-correct question — which the tool converts into the identity of those options as it reads them. For a
short-answer row, the answer column holds the model answer itself. A comma inside a cell must be inside
`"quotes"`; a row with more fields than the header is refused rather than read into the wrong columns.

## Where the bank lives, and who can read it

One JSON file at the path given by `-data`, printed when the tool starts and shown in the interface. It holds
your questions, **their answers**, your saved blueprints and every paper you have generated.

- It is written with **owner-only permissions (mode 0600)**: on the machine it runs on, the user account that
  runs the tool can read it, and no other account on that machine can.
- It is written **atomically** — to a temporary file in the same directory, then renamed into place — so an
  interrupted write cannot corrupt what you already had.
- If the file will not parse, the tool **refuses to start** rather than beginning with an empty bank it would
  overwrite the real one with on the next save.
- Back it up by copying that one file. It is the bank.

A question bank with its answer keys in it is a commercial asset, and this tool treats it as one:

- **No outbound network call of any kind.** No account, no telemetry, no analytics, no update check, no
  third-party script or font. The interface is embedded in the binary and the tool binds to loopback.
- **An answer key is never in anything handed to a candidate.** The printed paper is rendered from a data
  structure that has no field an answer could travel in; the key is a separate document at a separate address,
  marked *not for candidates* on its face and in its footer.
- An exported key's **filename names the paper, never the batch or the title** — a filename gets read over
  somebody's shoulder.

## Scope and accuracy — what it does NOT do

- **It is not a regulatory tool.** It implements no statute, cites no circular, and asserts no examination
  board's rules. It makes no claim that a paper generated with it meets any board's requirements.
- **It knows only what you typed in.** A question tagged wrongly stays tagged wrongly, and a paper built from
  a mis-tagged bank is balanced only on paper. Every paper prints a coverage table saying what it *actually*
  covers; that is the check that catches a bad tag.
- **No images, diagrams or equations.** A question is plain text. If your bank needs mathematical typesetting,
  this tool is not yet the right home for it.
- **No matching, assertion-reason or comprehension-passage formats**, and **no negative marking schemes**.
  Three shapes are supported: one correct option, more than one correct option, and short answer.
- **Marks are whole numbers.** Half-mark schemes cannot be entered.
- **No recommended blueprint.** The tool will not tell you what mix of difficulties or Bloom's levels a paper
  ought to have. That is your academic judgement and it stays yours.
- **No online delivery, no marking, no OMR scanning, no student records.** It makes papers and keys; what
  happens in the hall is elsewhere.
- **The printed layout was checked in a browser at A4, not on a printer.** Margins differ a little between
  printers and drivers. Every question is marked not to split across a page and is short enough that it does
  not have to, but print one paper before you print thirty.
- **A question is retired, never deleted**, and a generated paper is never edited or deleted. Both are
  deliberate: losing an item from a bank to a mis-click is not a recoverable mistake, and a generated paper is
  the record of what candidates were given.

## Licence

MIT. See [LICENSE](LICENSE).
