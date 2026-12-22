# Decision needed: JavaScriptCore's LGPL in anfra-node

For Holistics' licensing owner. One choice is open: how far anfra-node should go to meet the LGPL of two libraries inside it. The rest of the [third-party notices](third-party-notices.md) work doesn't depend on it.

## The problem

**What we ship.** anfra-node, the sidecar that compiles AML and AQL, is built with `bun build --compile`. That doesn't turn our JavaScript into machine code: it attaches our bundled JavaScript to a copy of the whole Bun program, the JavaScript runtime. So every anfra-node, inside every anfra release, contains all of Bun, and with it two libraries under the GNU Lesser General Public License (LGPL):

| Library | What it is | License | Used by anfra-node? |
|---|---|---|---|
| JavaScriptCore | WebKit's JavaScript engine (Apple and WebKit's contributors); it runs anfra-node's code | LGPL-2.0, or any later version | Yes, always |
| tinycc | A small C compiler, for Bun's `bun:ffi` | LGPL-2.1 | No, but it's in the binary, and a license applies to shipping code, not to running it |

anfra is open source (Apache-2.0) and published on GitHub, so anyone can download it and see Bun inside. anfra-node's own code is closed: its source is in the private holistics-core repo.

**What the LGPL asks.** It lets closed software use an LGPL library, on conditions. For a program that combines the library into one file, as anfra-node does, section 6 of LGPL-2.1 (LGPL-2.0 has the same) asks for four things:

| # | Condition | The license's words | Today |
|---|---|---|---|
| 1 | Say the library is used, and under the LGPL | "You must give prominent notice with each copy of the work that the Library is used in it and that the Library and its use are covered by this License." | **Met:** `anfra licenses` prints Bun's `LICENSE.md`, which says so |
| 2 | Include the LGPL's text | "You must supply a copy of this License." | **Not met:** Bun's `LICENSE.md` names the LGPL, without its text |
| 3 | Give the library's source | "Accompany the work with the complete corresponding machine-readable source code for the Library" (or a written offer of it) | **Mostly met:** Bun's `LICENSE.md` points to its WebKit source, public on GitHub, at the commit Bun pins |
| 4 | Let users change the library and rebuild the program, and allow that in our terms | "…with the complete machine-readable "work that uses the Library", as object code and/or source code, so that the user can modify the Library and then relink"; the terms must "permit modification of the work for the customer's own use and reverse engineering for debugging such modifications" | **Not met:** a user can't rebuild anfra-node with their own JavaScriptCore, because our bundled JavaScript isn't published |

Condition 4 asks for our *compiled* code, not our source: here, the minified JavaScript bundle, which is already inside every binary we ship.

**What others do.** Bun's own download (`bun-linux-x64.zip`) holds only the `bun` binary: no license file at all, neither Bun's nor the LGPL's. Many products that build with Bun ship nothing either. Common, and rarely enforced, but it doesn't change what the license says.

## What we do today

Option A below. anfra-node's notices carry Bun's `LICENSE.md`, which says JavaScriptCore and tinycc are inside and under the LGPL, and where their source is. Neither the LGPL's text nor anfra-node's JavaScript bundle is shipped. So conditions 1 and 3 are met, and 2 and 4 aren't.

**Why A, for now.** The engineering team chose it on 2026-12-17, and kept it on 2026-12-21, as a known, accepted risk until you decide:

- **The choice is yours, not ours.** Accepting a legal risk, or publishing anfra-node's bundle, is a licensing decision. Until it's made, A is the smallest step: nothing to undo whichever option you pick.
- **The risk is small in practice.** No enforcement of JavaScriptCore's LGPL against programs built with Bun is known.
- **It's where practice is.** Bun's own download carries no license files, Bun gives no guidance for compiled programs, and the other Bun-compiled projects we found stop at notices, some with the LGPL's text; none publishes its bundle ([How others handle it](#how-others-handle-it)).
- **Moving up later is cheap.** B is about 20 lines. C is a step in anfra-node's release and a short note; anfra needs no change, since it already uses an anfra-node a user runs (`ANFRA_NODE_URL`). Either can ship within a release, if a customer or a copyright holder asks.
- **The notices didn't wait for it.** Every other license in anfra is met by the notices work; holding it back for this one question would have left all of them unmet.
- **Why not B already.** It was in, then taken out on 2026-12-21, to carry what Bun itself publishes and keep the notices simple until you decide; it's the cheapest step up if you choose it.

## Why it's ours to meet, not only Bun's

It's natural to expect Bun's license to cover this, since Bun is the project that uses JavaScriptCore. It doesn't, for two reasons:

- **Bun's `LICENSE.md` names the LGPL; it doesn't include it.** It's Bun's own license (MIT) plus a list of what's built into Bun, with a link to JavaScriptCore's source and how to rebuild Bun. Bun's download ships no license file at all.
- **The LGPL's conditions apply to whoever distributes the library.** JavaScriptCore's copyright holders give their permission directly to everyone who ships their code, on the same terms. Bun ships JavaScriptCore inside `bun`, so the conditions apply to Bun. We ship it inside every anfra-node, inside every anfra release, so the same conditions apply to us, on their own. A gap in Bun's notice passes to us as our own gap: like copying a book that's missing a credit the author requires, the copy still owes it.

## How others handle it

Checked on 2026-12-22.

**Bun gives no answer for compiled executables.** Bun's licensing page says Bun "statically links JavaScriptCore (and WebKit), which is LGPL-2 licensed", quotes the relink condition, and explains how to rebuild Bun itself. It says nothing about programs made with `bun build --compile` ([Bun's license page](https://github.com/oven-sh/bun/blob/main/docs/project/license.mdx)). An issue asking Bun for guidance on exactly this, opened in January 2026, is still open with no reply from Bun's team ([oven-sh/bun#25931](https://github.com/oven-sh/bun/issues/25931)).

**Other teams shipping Bun-compiled programs have hit the same question, and chosen differently:**

| Project | What it decided | Our option |
|---|---|---|
| carlesandres/house | Ships a notices file with Bun's `LICENSE.md`, the LGPL-2.1 text, the Bun version and WebKit commit, and the rebuild steps; relies on Bun's and WebKit's public source rather than forking them ([#451](https://github.com/carlesandres/house/issues/451), closed 2026-12-17) | B, and a step toward C |
| kpgalligan/framejob | Listed notice plus relink, a swappable runtime, or nothing; the owner kept a notice only, and plans to replace Bun ([#380](https://github.com/kpgalligan/framejob/issues/380), closed 2026-11-11) | A, then E |
| yooz-labs/remi | Ships Bun's notices; whether to offer relinking is left open as "a licensing call, not an engineering one" ([#1256](https://github.com/yooz-labs/remi/issues/1256), open) | A or B, undecided |

**For LGPL libraries linked into closed programs in general, the established answers are:**

- **Keep the LGPL library a separate file** that users can replace (dynamic linking). The usual route, and the easiest to meet: Chrome and Electron apps ship FFmpeg as its own library file. Our option D.
- **Give users the program's compiled parts so they can relink** with a changed library: object files, not source. The LGPL allows it, and FFmpeg's developers point static users to it, but companies seldom do it, since compiled parts are easier to reverse-engineer ([FFmpeg list](https://ffmpeg.org/pipermail/ffmpeg-devel/2012-May/124935.html), [Qt forum](https://forum.qt.io/post/318067)). Our option C: for anfra-node, the compiled part is the JavaScript bundle.
- **Buy a commercial license**, where the library offers one: Qt does, which removes the LGPL conditions for static builds ([Qt forum](https://forum.qt.io/topic/79542/static-compile-w-o-commercial-license)). WebKit offers none, so this isn't open to us.
- **Use a runtime with a permissive license.** Deno's `deno compile` and Node.js's single executables embed V8, under BSD, so they don't raise the question. Our option E.

So far, practice with Bun-compiled programs ranges from notices only to notices with the LGPL text and rebuild steps; none of the projects found publishes its bundle. That's consistent with this being rarely enforced, and with Bun itself giving no guidance; it doesn't change what the license says. These are other teams' readings, not legal advice.

## The options

Each option builds on the one before it, unless it says otherwise.

**Option A: change nothing.**
- **What we ship:** Bun's `LICENSE.md` in the notices, as today.
- **Conditions met:** 1 and 3. Not 2 (the LGPL's text) or 4 (users can rebuild).
- **Work:** none.

**Option B: also ship the LGPL's text.**
- **What changes:** the notices also carry the license files of the two LGPL libraries, JavaScriptCore's (LGPL-2.0) and tinycc's (LGPL-2.1), fetched from their source at the exact versions Bun builds with, as Bun's `LICENSE.md` is fetched today.
- **Conditions met:** 1, 2 and 3. Not 4.
- **Work:** about 20 lines in `notices.mjs`, no upkeep. `anfra licenses` gets about 1,000 lines longer.

**Option C: B, and let users rebuild anfra-node with their own JavaScriptCore.**
- **What changes:**
  1. Each anfra-node release also publishes its JavaScript bundle: the compiled, minified code that's inside the binary, not our source.
  2. A short note says how to use it: rebuild Bun with your own changed JavaScriptCore (Bun documents how), run the bundle on it, and tell anfra to use that anfra-node with `ANFRA_NODE_URL`, which anfra already supports.
  3. You confirm that the terms anfra-node ships under allow changing it for one's own use, and reverse engineering to debug such changes, as section 6 asks.
- **Conditions met:** all four.
- **Work:** about a day: a step in anfra-node's release, the note, and your check of the terms. Almost no upkeep: each release publishes its bundle.
- **Side effect:** our minified JavaScript becomes a public download. It's already inside every binary anyone can download, so little new is exposed, and our source stays private.

**Option D (instead of C): ship Bun as a separate file.**
- **What changes:** anfra-node stops being one file. It becomes our JavaScript bundle plus a separate Bun program, which a user can replace with their own build, the way Chrome ships FFmpeg as its own `ffmpeg.dll`. With B's license texts.
- **Conditions met:** all four.
- **Work:** days: anfra's way of starting, unpacking and updating anfra-node changes, and two files must be kept in step.

**Option E (instead of all the above): stop using Bun.**
- **What changes:** anfra-node runs on Node.js instead of Bun. Node.js's engine, V8, is under a permissive license (BSD), so no LGPL code is left.
- **Conditions met:** the question goes away.
- **Work:** weeks: a different runtime, packaging and binary size, and anfra-node's build is redone, for a licensing reason.

| Option | What it is | LGPL conditions met | Work |
|---|---|---|---|
| A | Change nothing | 1, 3 | None |
| B | Also ship the LGPL's text | 1, 2, 3 | ~20 lines |
| C | B, and publish anfra-node's bundle so users can rebuild it | All | ~1 day |
| D | Ship Bun as a separate, replaceable file | All | Days |
| E | Stop using Bun | No LGPL left | Weeks |

## What can happen if we change nothing (option A)

From most to least likely:

| What | How likely | What it costs |
|---|---|---|
| Nothing | Most likely: enforcement of JavaScriptCore's LGPL against products built with Bun isn't known | Nothing |
| A user asks how to rebuild anfra-node with their own JavaScriptCore | Low | We'd need C, done under time pressure |
| A large customer's legal review flags an LGPL library linked into a binary, with no way to rebuild it | Low, and growing as anfra is sold to larger companies | A deal slows down until we do C |
| A copyright holder says we're breaking the LGPL | Very low | The serious one: section 8 says shipping it "except as expressly provided under this License … is void, and will automatically terminate your rights under this License". The LGPL-2.x has no grace period to fix it. In theory, anfra couldn't ship anfra-node, and so anfra, until the copyright holders allowed it again. In practice, a request to fix it usually comes first, but the license doesn't promise one |

This is the engineering team's reading of the license, not legal advice.

## The question

**Which option should anfra-node follow?**

- A: change nothing.
- B: also ship the LGPL's text.
- C: B, and publish anfra-node's bundle so users can rebuild it.
- D: ship Bun as a separate, replaceable file.
- E: stop using Bun.

Our recommendation is **C, publish the bundle**. It meets all four conditions for about a day of work and almost no upkeep, exposes nothing that isn't already in the binary, and keeps anfra-node on Bun. If publishing the bundle is a concern, **B, ship the LGPL's text**, is a cheap step up from today. D and E only make sense if Bun itself becomes a problem.

If you choose C, one more answer is needed from you: do the terms anfra-node ships under allow changing it for one's own use, and reverse engineering to debug that? anfra itself is Apache-2.0, which allows both; whether that covers anfra-node, whose source is closed, is for you to confirm.
